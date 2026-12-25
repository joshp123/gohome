package hikvision

import (
	"context"
	"encoding/xml"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	hikvisionv1 "github.com/joshp123/gohome/proto/gen/plugins/hikvision/v1"
)

// The camera's alarm log holds the alarms it raised: those its detection
// filter accepted, which for motion filtered to people and vehicles means a
// person or vehicle. The raw alert stream, by contrast, carries every
// reaction of the motion detector before that filter.
const (
	// The search ends this far after now, in case the camera clock runs ahead.
	alarmLogClockAhead = time.Hour
	alarmLogPageSize   = 100
	alarmLogMaxEntries = 5000
)

type logSearchXML struct {
	XMLName    xml.Name `xml:"CMSearchDescription"`
	SearchID   string   `xml:"searchID"`
	MetaID     string   `xml:"metaId"`
	Start      string   `xml:"timeSpanList>timeSpan>startTime"`
	End        string   `xml:"timeSpanList>timeSpan>endTime"`
	MaxResults int      `xml:"maxResults"`
	Position   int      `xml:"searchResultPostion"` // sic: ISAPI's spelling
}

type logSearchResultXML struct {
	Status  string `xml:"responseStatusStrg"` // OK, MORE or NO MATCHES
	Entries []struct {
		MetaID string `xml:"logDescriptor>metaId"`
		Time   string `xml:"logDescriptor>StartDateTime"`
	} `xml:"matchList>searchMatchItem"`
}

// alarmLogEntry is one line of the alarm log: an alarm starting or stopping.
type alarmLogEntry struct {
	alarmType string // the alarm, without Start/Stop, e.g. "motion"
	logType   string // the camera's own word, e.g. "motionStart"
	starts    bool
	channel   uint32
	at        time.Time
}

const isapiTimeLayout = "2006-01-02T15:04:05Z"

// parseAlarmLogEntry reads a metaId such as log.hikvision.com/Alarm/motionStart/1.
// It returns false for lines that are not an alarm starting or stopping.
func parseAlarmLogEntry(metaID, at string) (alarmLogEntry, bool) {
	parts := strings.Split(metaID, "/")
	if len(parts) < 3 || parts[1] != "Alarm" {
		return alarmLogEntry{}, false
	}
	entry := alarmLogEntry{logType: parts[2]}
	switch {
	case strings.HasSuffix(entry.logType, "Start"):
		entry.alarmType, entry.starts = strings.TrimSuffix(entry.logType, "Start"), true
	case strings.HasSuffix(entry.logType, "Stop"):
		entry.alarmType = strings.TrimSuffix(entry.logType, "Stop")
	default:
		return alarmLogEntry{}, false
	}
	if len(parts) > 3 {
		channel, err := strconv.ParseUint(parts[3], 10, 32)
		if err != nil {
			return alarmLogEntry{}, false
		}
		entry.channel = uint32(channel)
	}
	t, err := time.Parse(isapiTimeLayout, at)
	if err != nil {
		return alarmLogEntry{}, false
	}
	entry.at = t
	return entry, entry.alarmType != ""
}

var alarmKinds = map[string]hikvisionv1.EventKind{
	"motion": hikvisionv1.EventKind_EVENT_KIND_MOTION,
}

func alarmKind(alarmType string) hikvisionv1.EventKind {
	if kind, ok := alarmKinds[strings.ToLower(alarmType)]; ok {
		return kind
	}
	return hikvisionv1.EventKind_EVENT_KIND_OTHER
}

// readAlarmLog returns the alarm starts and stops logged between since and
// until, oldest first.
func (c *Client) readAlarmLog(ctx context.Context, since, until time.Time) ([]alarmLogEntry, error) {
	search := logSearchXML{
		SearchID:   newSearchID(),
		MetaID:     "log.std-cgi.com/Alarm",
		Start:      since.UTC().Format(isapiTimeLayout),
		End:        until.UTC().Format(isapiTimeLayout),
		MaxResults: alarmLogPageSize,
	}
	seen := map[alarmLogEntry]bool{}
	var entries []alarmLogEntry
	for {
		var result logSearchResultXML
		if err := c.search(ctx, pathLogSearch, search, &result); err != nil {
			return nil, err
		}
		for _, item := range result.Entries {
			// Pages shift when the camera logs something new; a repeat is the same line.
			if entry, ok := parseAlarmLogEntry(item.MetaID, item.Time); ok && !seen[entry] {
				seen[entry] = true
				entries = append(entries, entry)
			}
		}
		search.Position += len(result.Entries)
		if result.Status != "MORE" || len(result.Entries) == 0 {
			break
		}
		if search.Position >= alarmLogMaxEntries {
			return nil, fmt.Errorf("alarm log search: more than %d entries", alarmLogMaxEntries)
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if !entries[i].at.Equal(entries[j].at) {
			return entries[i].at.Before(entries[j].at)
		}
		return entries[i].starts && !entries[j].starts
	})
	return entries, nil
}

func newSearchID() string {
	h := randomHex(16)
	return strings.ToUpper(h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32])
}

// alarm is one alarm, paired from its start and stop lines.
type alarm struct {
	Kind      hikvisionv1.EventKind
	AlarmType string // e.g. "motion"
	LogType   string // the start line's word, e.g. "motionStart"
	Channel   uint32
	Start     time.Time
	End       time.Time // zero while under way
}

func (a *alarm) state() hikvisionv1.EventState {
	if a.End.IsZero() {
		return hikvisionv1.EventState_EVENT_STATE_ACTIVE
	}
	return hikvisionv1.EventState_EVENT_STATE_INACTIVE
}

// pairAlarms turns log lines, oldest first, into alarms, oldest first. A stop
// ends the latest open alarm of its type and channel. A stop whose start is
// not among the lines is left out.
//
// When one alarm stops in the second that the next one starts, the start comes
// first here, because an alarm can also start and stop within one second. So a
// stop in the second of a start that replaced an open alarm ends that earlier
// alarm.
func pairAlarms(entries []alarmLogEntry) []*alarm {
	var alarms []*alarm
	open, replaced := map[string]*alarm{}, map[string]*alarm{}
	for _, entry := range entries {
		slot := entry.alarmType + "/" + strconv.FormatUint(uint64(entry.channel), 10)
		if entry.starts {
			a := &alarm{Kind: alarmKind(entry.alarmType), AlarmType: entry.alarmType, LogType: entry.logType,
				Channel: entry.channel, Start: entry.at}
			alarms = append(alarms, a)
			open[slot], replaced[slot] = a, open[slot]
			continue
		}
		if earlier := replaced[slot]; earlier != nil && entry.at.Equal(open[slot].Start) {
			earlier.End = entry.at
			delete(replaced, slot)
			continue
		}
		if a := open[slot]; a != nil && !entry.at.Before(a.Start) {
			a.End = entry.at
			delete(open, slot)
			delete(replaced, slot)
		}
	}
	return alarms
}

// ListAlarms reads the alarms that started between since and until, oldest first.
func (c *Client) ListAlarms(ctx context.Context, since, until time.Time) ([]alarm, error) {
	// Read on to now, so an alarm that starts before until has its end however long it lasted.
	entries, err := c.readAlarmLog(ctx, since, time.Now().Add(alarmLogClockAhead))
	if err != nil {
		return nil, err
	}
	var alarms []alarm
	for _, a := range pairAlarms(entries) {
		if a.Start.Before(until) {
			alarms = append(alarms, *a)
		}
	}
	return alarms, nil
}
