package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	configv1 "github.com/joshp123/gohome/proto/gen/config/v1"
	"golang.org/x/oauth2"
)

const refreshInterval = 10 * time.Minute

var ErrScopeMismatch = errors.New("oauth scope mismatch")

// Manager manages OAuth refresh tokens and access token caching.
type Manager struct {
	decl       Declaration
	blobStore  BlobStore
	httpClient *http.Client

	mu              sync.Mutex
	accessToken     string
	expiresAt       time.Time
	refreshToken    string
	scope           string
	clientID        string
	clientSecret    string
	refreshInFlight bool
	lastRefreshErr  string
	config          *oauth2.Config
}

// StartManager opens the provider's saved sign-in, from the state file, object storage or the bootstrap
// file in that order, and keeps its token fresh for as long as gohome runs.
func StartManager(decl Declaration, bootstrapFile string, cfg *configv1.OAuthConfig) (*Manager, error) {
	bootstrap, err := BootstrapFor(decl, bootstrapFile)
	if err != nil {
		return nil, err
	}
	blobStore, err := NewS3Store(cfg)
	if err != nil {
		return nil, err
	}
	manager, err := NewManager(decl, bootstrap, blobStore)
	if err != nil {
		return nil, err
	}
	manager.Start(context.Background())
	return manager, nil
}

// BootstrapFor reads the provider's client credentials: the published ones where it has them, else the file.
func BootstrapFor(decl Declaration, bootstrapFile string) (Bootstrap, error) {
	if bootstrapFile == "" && decl.ClientID != "" {
		return Bootstrap{ClientID: decl.ClientID, ClientSecret: decl.ClientSecret}, nil
	}
	if bootstrapFile == "" {
		return Bootstrap{}, fmt.Errorf("%s.bootstrap_file is required", decl.Provider)
	}
	return LoadBootstrap(bootstrapFile)
}

func NewManager(decl Declaration, bootstrap Bootstrap, blobStore BlobStore) (*Manager, error) {
	if err := bootstrap.Validate(); err != nil {
		return nil, fmt.Errorf("bootstrap: %w", err)
	}

	m := &Manager{
		decl:         decl,
		blobStore:    blobStore,
		httpClient:   &http.Client{Timeout: 15 * time.Second},
		clientID:     bootstrap.ClientID,
		clientSecret: bootstrap.ClientSecret,
		config: &oauth2.Config{
			ClientID:     bootstrap.ClientID,
			ClientSecret: bootstrap.ClientSecret,
			Endpoint: oauth2.Endpoint{
				AuthURL:  decl.AuthorizeURL,
				TokenURL: decl.TokenURL,
			},
			Scopes: strings.Fields(decl.Scope),
		},
	}

	state, err := m.loadInitialState(bootstrap)
	if err != nil {
		return nil, err
	}

	m.refreshToken = state.RefreshToken
	m.scope = state.Scope

	return m, nil
}

// Start refreshes the token now and keeps it fresh until ctx ends.
func (m *Manager) Start(ctx context.Context) {
	m.refreshIfNeeded(ctx)
	go func() {
		for {
			m.mu.Lock()
			delay := min(refreshInterval, time.Until(m.expiresAt)-time.Minute)
			m.mu.Unlock()
			// Retry failed refreshes without spinning on an expired token.
			delay = max(delay, 30*time.Second)
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				m.refreshIfNeeded(ctx)
			}
		}
	}()
}

func (m *Manager) currentAccessToken() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.accessToken != "" && time.Until(m.expiresAt) > 30*time.Second {
		return m.accessToken, nil
	}

	tokenValid.WithLabelValues(m.decl.Provider).Set(0)
	return "", fmt.Errorf("oauth token unavailable")
}

const defaultHTTPTimeout = 15 * time.Second

// HTTPClient returns a copy of base that signs each request with the current token. When base is nil
// or has no timeout, defaultHTTPTimeout applies. When the provider refuses a token, the caller gets
// the 401 and a refresh starts.
func (m *Manager) HTTPClient(base *http.Client) *http.Client {
	var client http.Client
	if base != nil {
		client = *base
	}
	if client.Timeout == 0 {
		client.Timeout = defaultHTTPTimeout
	}
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	client.Transport = bearerTransport{manager: m, base: transport}
	return &client
}

type bearerTransport struct {
	manager *Manager
	base    http.RoundTripper
}

func (t bearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	token, err := t.manager.currentAccessToken()
	if err != nil {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, err
	}
	signed := req.Clone(req.Context())
	signed.Header.Set("Authorization", "Bearer "+token)
	resp, err := t.base.RoundTrip(signed)
	if err == nil && resp.StatusCode == http.StatusUnauthorized {
		t.manager.triggerRefresh()
	}
	return resp, err
}

// triggerRefresh refreshes in the background, apart from the request that was refused: that request is
// about to end, and a refresh cut off with it could lose a rotated token.
func (m *Manager) triggerRefresh() {
	m.mu.Lock()
	if m.refreshInFlight {
		m.mu.Unlock()
		return
	}
	m.refreshInFlight = true
	m.mu.Unlock()

	go func() {
		defer func() {
			m.mu.Lock()
			m.refreshInFlight = false
			m.mu.Unlock()
		}()
		m.refreshAndLog(context.Background())
	}()
}

func (m *Manager) refreshIfNeeded(ctx context.Context) {
	m.mu.Lock()
	need := m.accessToken == "" || time.Until(m.expiresAt) <= refreshInterval
	if !need || m.refreshInFlight {
		m.mu.Unlock()
		return
	}
	m.refreshInFlight = true
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		m.refreshInFlight = false
		m.mu.Unlock()
	}()

	m.refreshAndLog(ctx)
}

// refreshAndLog logs a refresh failure when it first appears or changes, and the recovery after one.
// Callers hold refreshInFlight, so only one runs at a time.
func (m *Manager) refreshAndLog(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	msg := ""
	if err := m.refresh(ctx); err != nil {
		msg = err.Error()
	}
	switch {
	case msg == m.lastRefreshErr:
	case msg == "":
		log.Printf("oauth %s: token refresh recovered", m.decl.Provider)
	default:
		log.Printf("oauth %s: %s", m.decl.Provider, msg)
	}
	m.lastRefreshErr = msg
}

func (m *Manager) refresh(ctx context.Context) error {
	ctx = context.WithValue(ctx, oauth2.HTTPClient, m.httpClient)
	source := m.config.TokenSource(ctx, &oauth2.Token{RefreshToken: m.refreshToken})
	token, err := source.Token()
	if err != nil {
		refreshFailure.WithLabelValues(m.decl.Provider).Inc()
		tokenValid.WithLabelValues(m.decl.Provider).Set(0)
		var retrieveErr *oauth2.RetrieveError
		if errors.As(err, &retrieveErr) {
			body := strings.TrimSpace(string(retrieveErr.Body))
			return fmt.Errorf("token refresh failed %d: %s", retrieveErr.Response.StatusCode, body)
		}
		return err
	}

	m.mu.Lock()
	m.accessToken = token.AccessToken
	m.expiresAt = token.Expiry
	if token.RefreshToken != "" {
		m.refreshToken = token.RefreshToken
	}
	m.mu.Unlock()

	state := State{
		SchemaVersion: SchemaVersion,
		ClientID:      m.clientID,
		ClientSecret:  m.clientSecret,
		RefreshToken:  m.refreshToken,
		Scope:         m.scope,
	}

	if err := WriteState(m.decl.StatePath, state); err != nil {
		refreshFailure.WithLabelValues(m.decl.Provider).Inc()
		return fmt.Errorf("persist state: %w", err)
	}
	m.mirrorToBlob(ctx, state)
	refreshSuccess.WithLabelValues(m.decl.Provider).Inc()
	tokenValid.WithLabelValues(m.decl.Provider).Set(1)
	return nil
}

func (m *Manager) loadInitialState(bootstrap Bootstrap) (State, error) {
	local, localErr := LoadState(m.decl.StatePath)
	if localErr == nil {
		if err := checkStateFile(m.decl.StatePath); err != nil {
			return State{}, err
		}
		if local.Scope != "" && local.Scope != m.decl.Scope {
			scopeMismatch.WithLabelValues(m.decl.Provider).Inc()
			return State{}, ErrScopeMismatch
		}
		if local.Scope == "" {
			local.Scope = m.decl.Scope
		}
		local.ClientID = bootstrap.ClientID
		local.ClientSecret = bootstrap.ClientSecret
		m.mirrorToBlob(context.Background(), local)
		return local, nil
	}

	blob, blobErr := m.loadFromBlob(context.Background())
	if blobErr == nil {
		blob.ClientID = bootstrap.ClientID
		blob.ClientSecret = bootstrap.ClientSecret
		if blob.Scope == "" {
			blob.Scope = m.decl.Scope
		}
		if blob.Scope != m.decl.Scope {
			scopeMismatch.WithLabelValues(m.decl.Provider).Inc()
			return State{}, ErrScopeMismatch
		}
		if err := WriteState(m.decl.StatePath, blob); err != nil {
			return State{}, err
		}
		m.mirrorToBlob(context.Background(), blob)
		return blob, nil
	}

	if !errors.Is(blobErr, ErrBlobNotFound) {
		if !errors.Is(localErr, ErrStateNotFound) {
			return State{}, localErr
		}
		return State{}, blobErr
	}

	if bootstrap.RefreshToken == "" {
		return State{}, fmt.Errorf("bootstrap missing refresh_token; run oauth runner")
	}

	state := State{
		SchemaVersion: SchemaVersion,
		ClientID:      bootstrap.ClientID,
		ClientSecret:  bootstrap.ClientSecret,
		RefreshToken:  bootstrap.RefreshToken,
		Scope:         bootstrap.Scope,
	}
	if state.Scope == "" {
		state.Scope = m.decl.Scope
	}
	if state.Scope != m.decl.Scope {
		scopeMismatch.WithLabelValues(m.decl.Provider).Inc()
		return State{}, ErrScopeMismatch
	}

	if err := WriteState(m.decl.StatePath, state); err != nil {
		return State{}, err
	}
	m.mirrorToBlob(context.Background(), state)

	return state, nil
}

func (m *Manager) loadFromBlob(ctx context.Context) (State, error) {
	data, err := m.blobStore.Load(ctx, m.decl.Provider)
	if err != nil {
		return State{}, err
	}
	return DecodeState(data)
}

// mirrorToBlob saves the state to object storage. gohome keeps running on the local copy if it fails.
func (m *Manager) mirrorToBlob(ctx context.Context, state State) {
	if err := m.persistBlob(ctx, state); err != nil {
		log.Printf("oauth %s: mirror to object storage failed: %v", m.decl.Provider, err)
		remotePersistOK.WithLabelValues(m.decl.Provider).Set(0)
		return
	}
	remotePersistOK.WithLabelValues(m.decl.Provider).Set(1)
}

func (m *Manager) persistBlob(ctx context.Context, state State) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return m.blobStore.Save(ctx, m.decl.Provider, data)
}

func checkStateFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Mode().Perm() != 0o600 {
		return fmt.Errorf("state file %s must have 0600 permissions", path)
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		if int(stat.Uid) != os.Geteuid() {
			return fmt.Errorf("state file %s must be owned by uid %d", path, os.Geteuid())
		}
	}
	return nil
}
