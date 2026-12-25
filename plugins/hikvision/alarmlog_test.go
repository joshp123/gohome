package hikvision

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	hikvisionv1 "github.com/joshp123/gohome/proto/gen/plugins/hikvision/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// fakeSearches answers the two searches like the camera: newest first, in
// pages, with responseStatusStrg MORE while more remain.
type fakeSearches struct {
	mu         sync.Mutex
	logLines   []fakeLogLine
	recordings [][2]time.Time
}

type fakeLogLine struct {
	metaID string
	at     time.Time
}

func (f *fakeSearches) log(metaID string, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logLines = append(f.logLines, fakeLogLine{metaID, at})
}

// alarm logs a motion alarm the way the camera does: a start and, five seconds later, a stop.
func (f *fakeSearches) alarm(start time.Time, stopped bool) {
	f.log("log.hikvision.com/Alarm/motionStart/1", start)
	if stopped {
		f.log("log.hikvision.com/Alarm/motionStop/1", start.Add(5*time.Second))
	}
}

func (f *fakeSearches) serve(t *testing.T, w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var terms struct {
		MetaID     string   `xml:"metaId"`
		TrackIDs   []string `xml:"trackIDList>trackID"`
		Start      string   `xml:"timeSpanList>timeSpan>startTime"`
		End        string   `xml:"timeSpanList>timeSpan>endTime"`
		MaxResults int      `xml:"maxResults"`
		Position   int      `xml:"searchResultPostion"`
	}
	if err := xml.Unmarshal(body, &terms); err != nil {
		t.Errorf("search terms: %v", err)
		return
	}
	start, _ := time.Parse(isapiTimeLayout, terms.Start)
	end, _ := time.Parse(isapiTimeLayout, terms.End)
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/xml")
	if r.URL.Path == pathRecordingSearch {
		var items string
		for _, rec := range f.recordings {
			if rec[0].Before(end) && rec[1].After(start) {
				items += fmt.Sprintf("<searchMatchItem><trackID>101</trackID><timeSpan><startTime>%s</startTime><endTime>%s</endTime></timeSpan></searchMatchItem>",
					rec[0].Format(isapiTimeLayout), rec[1].Format(isapiTimeLayout))
			}
		}
		fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><CMSearchResult><responseStatus>true</responseStatus><matchList>%s</matchList></CMSearchResult>`, items)
		return
	}
	var lines []fakeLogLine
	for _, line := range f.logLines {
		if !line.at.Before(start) && !line.at.After(end) && strings.HasPrefix(line.metaID, "log.hikvision.com/Alarm") {
			lines = append(lines, line)
		}
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].at.After(lines[j].at) })
	page := lines[min(terms.Position, len(lines)):]
	more := len(page) > terms.MaxResults
	page = page[:min(len(page), terms.MaxResults)]
	status := "OK"
	switch {
	case len(lines) == 0:
		status = "NO MATCHES"
	case more:
		status = "MORE"
	}
	var items string
	for _, line := range page {
		items += fmt.Sprintf("<searchMatchItem><logDescriptor><metaId>%s</metaId><StartDateTime>%s</StartDateTime></logDescriptor></searchMatchItem>",
			line.metaID, line.at.UTC().Format(isapiTimeLayout))
	}
	fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><CMSearchResult><responseStatus>true</responseStatus><responseStatusStrg>%s</responseStatusStrg><totalMatches>%d</totalMatches><matchList>%s</matchList></CMSearchResult>`,
		status, len(lines), items)
}

func TestParseAlarmLogEntry(t *testing.T) {
	at := "2000-01-01T12:00:00Z"
	start, ok := parseAlarmLogEntry("log.hikvision.com/Alarm/motionStart/1", at)
	if !ok || !start.starts || start.alarmType != "motion" || start.channel != 1 || start.logType != "motionStart" {
		t.Fatalf("start: %+v %v", start, ok)
	}
	stop, ok := parseAlarmLogEntry("log.hikvision.com/Alarm/motionStop/1", at)
	if !ok || stop.starts || stop.alarmType != "motion" {
		t.Fatalf("stop: %+v %v", stop, ok)
	}
	for _, metaID := range []string{"log.hikvision.com/Operation/remoteGetPara", "log.hikvision.com/Alarm/somethingElse/1", "log.hikvision.com/Alarm/motionStart/x"} {
		if _, ok := parseAlarmLogEntry(metaID, at); ok {
			t.Errorf("%s parsed as an alarm", metaID)
		}
	}
	if _, ok := parseAlarmLogEntry("log.hikvision.com/Alarm/motionStart/1", "yesterday"); ok {
		t.Error("bad time parsed")
	}
}

func TestPairAlarms(t *testing.T) {
	base := time.Date(2000, 1, 1, 12, 0, 0, 0, time.UTC)
	line := func(word string, offset time.Duration) alarmLogEntry {
		entry, _ := parseAlarmLogEntry("log.hikvision.com/Alarm/"+word+"/1", base.Add(offset).Format(isapiTimeLayout))
		return entry
	}
	alarms := pairAlarms([]alarmLogEntry{
		line("motionStop", 0), // its start is before the search: left out
		line("motionStart", 10*time.Second), line("motionStop", 15*time.Second),
		line("motionStart", 20*time.Second), // under way
	})
	if len(alarms) != 2 {
		t.Fatalf("want 2 alarms, got %d", len(alarms))
	}
	if alarms[0].Start != base.Add(10*time.Second) || alarms[0].End != base.Add(15*time.Second) || alarms[0].Kind != hikvisionv1.EventKind_EVENT_KIND_MOTION {
		t.Fatalf("first: %+v", alarms[0])
	}
	if !alarms[1].End.IsZero() {
		t.Fatal("open alarm has an end")
	}
}

// The camera can log one alarm's stop and the next one's start in the same second.
func TestPairAlarmsInTheSameSecond(t *testing.T) {
	camera := newFakeCamera(t)
	base := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	camera.searches.alarm(base, true)
	camera.searches.alarm(base.Add(5*time.Second), true)
	camera.searches.log("log.hikvision.com/Alarm/motionStart/1", base.Add(time.Minute))
	camera.searches.log("log.hikvision.com/Alarm/motionStop/1", base.Add(time.Minute))
	alarms, err := camera.client(t, testPassword).ListAlarms(context.Background(), base, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range alarms {
		got = append(got, fmt.Sprintf("%s for %s", a.Start.Sub(base), a.End.Sub(a.Start)))
	}
	if want := "0s for 5s, 5s for 5s, 1m0s for 0s"; strings.Join(got, ", ") != want {
		t.Fatalf("alarms: %s; want %s", strings.Join(got, ", "), want)
	}
}

func TestAlarmLogReadsEveryPage(t *testing.T) {
	camera := newFakeCamera(t)
	now := time.Now().UTC().Truncate(time.Second)
	first := now.Add(-6 * 24 * time.Hour)
	for i := range 140 {
		camera.searches.alarm(first.Add(time.Duration(i)*time.Hour), true)
	}
	alarms, err := camera.client(t, testPassword).ListAlarms(context.Background(), first.Add(-time.Minute), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(alarms) != 140 {
		t.Fatalf("listed %d alarms, want 140", len(alarms))
	}
	for i, a := range alarms {
		if !a.Start.Equal(first.Add(time.Duration(i)*time.Hour)) || a.End.Sub(a.Start) != 5*time.Second {
			t.Fatalf("alarm %d: %+v", i, a)
		}
	}
}

func TestListAlarmsRPC(t *testing.T) {
	camera := newFakeCamera(t)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	camera.searches.alarm(start, true)
	listed, err := (&service{client: camera.client(t, testPassword)}).ListAlarms(context.Background(),
		&hikvisionv1.ListAlarmsRequest{Since: timestamppb.New(start.Add(-time.Minute))})
	if err != nil || len(listed.GetAlarms()) != 1 {
		t.Fatalf("ListAlarms: %v %v", listed, err)
	}
	if a := listed.Alarms[0]; !a.GetStartedAt().AsTime().Equal(start) || a.GetDuration().AsDuration() != 5*time.Second || a.GetCameraAlarmType() != "motionStart" {
		t.Fatalf("alarm: %v", a)
	}
}

func TestClientOnlyPostsSearches(t *testing.T) {
	camera := newFakeCamera(t)
	client := camera.client(t, testPassword)
	if resp, err := client.request(context.Background(), client.readClient, http.MethodPost, pathDeviceInfo, []byte("<x/>")); err == nil {
		_ = resp.Body.Close()
		t.Fatal("client POSTed to a settings resource")
	}
	if resp, err := client.request(context.Background(), client.readClient, http.MethodPut, pathLogSearch, []byte("<x/>")); err == nil {
		_ = resp.Body.Close()
		t.Fatal("client sent a PUT")
	}
}

func TestPlaybackPlaylistKeepsCredentialsInsideTheURL(t *testing.T) {
	client := NewClient(Config{BaseURL: "http://192.0.2.20:85", Username: "agent", Password: "it's@me/' \n:x"})
	at := time.Date(2000, 1, 1, 12, 0, 7, 0, time.UTC)
	playlist, err := client.playbackPlaylist(at)
	if err != nil {
		t.Fatal(err)
	}
	want := "ffconcat version 1.0\nfile 'rtsp://agent:it%27s%40me%2F%27%20%0A%3Ax@192.0.2.20:554/Streaming/tracks/101/?starttime=20000101T120007Z'\noption rtsp_transport tcp\n"
	if playlist != want {
		t.Fatalf("playlist:\n%q\nwant\n%q", playlist, want)
	}
}

func TestRecordedFrameRoutes(t *testing.T) {
	client := newFakeCamera(t).client(t, testPassword)
	plugin := Plugin{client: client, frames: newRecordedFrames(client)}
	mux := http.NewServeMux()
	plugin.RegisterHTTP(mux)
	get := func(method, target string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(method, target, nil))
		return response
	}
	if r := get("GET", frameEndpoint+"?at=yesterday"); r.Code != 400 {
		t.Fatalf("bad time: %d", r.Code)
	}
	if r := get("POST", frameEndpoint+"?at=2000-01-01T12:00:00Z"); r.Code != 405 {
		t.Fatalf("POST: %d", r.Code)
	}
	if r := get("GET", frameEndpoint+"?at=2000-01-01T12:00:00Z"); r.Code != 404 || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("no recording: %d %v", r.Code, r.Header())
	}
}
