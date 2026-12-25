package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/joshp123/gohome/internal/config"
	"github.com/joshp123/gohome/internal/oauth"
	"github.com/joshp123/gohome/plugins/daikin"
	"github.com/joshp123/gohome/plugins/tado"
	"github.com/joshp123/gohome/plugins/weheat"
	configv1 "github.com/joshp123/gohome/proto/gen/config/v1"
	"golang.org/x/oauth2"
)

func oauthMain(args []string) {
	if len(args) == 0 {
		oauthUsage()
		os.Exit(2)
	}

	switch args[0] {
	case "auth-code":
		authCodeCmd(args[1:])
	case "device":
		deviceCmd(args[1:])
	case "persist":
		persistCmd(args[1:])
	default:
		oauthUsage()
		os.Exit(2)
	}
}

func oauthUsage() {
	fmt.Println("gohome oauth <command> [args]")
	fmt.Println("")
	fmt.Println("Commands:")
	fmt.Println("  auth-code --provider <id> --redirect-url <url> [--config <path>] [--no-open]")
	fmt.Println("  device --provider <id> [--config <path>] [--no-open]")
	fmt.Println("  persist --provider <id> --state <path> [--config <path>]")
}

// oauthOptions are the flags the three commands share.
type oauthOptions struct {
	provider   string
	configPath string
	cleanup    bool
	jsonOut    bool
	printToken bool
	skipBlob   bool
	// stateOut is the recovery copy of the state, statePath the file the daemon reads.
	stateOut  string
	statePath string
}

func (o *oauthOptions) addFlags(flags *flag.FlagSet) {
	flags.StringVar(&o.provider, "provider", "", "OAuth provider ID")
	flags.StringVar(&o.configPath, "config", config.DefaultPath, "Path to config.pbtxt")
	flags.BoolVar(&o.cleanup, "cleanup", false, "Remove temp state file after successful persist")
	flags.BoolVar(&o.jsonOut, "json", false, "Output JSON to stdout")
	flags.BoolVar(&o.printToken, "print-token", false, "Include refresh token in output")
	flags.BoolVar(&o.skipBlob, "skip-blob", false, "Skip blob storage persistence")
}

func (o *oauthOptions) addSignInFlags(flags *flag.FlagSet) {
	flags.StringVar(&o.stateOut, "state-out", "", "Write OAuth state to this temp file")
	flags.StringVar(&o.statePath, "state-path", "", "Override persisted state path")
}

// loadProvider reads the config and the provider's OAuth declaration, or exits.
func loadProvider(opts oauthOptions) (*configv1.Config, oauth.Declaration) {
	cfg, err := config.Load(opts.configPath)
	if err != nil {
		fatal("oauth", err)
	}
	decl, err := lookupDeclaration(opts.provider)
	if err != nil {
		fatal("oauth", err)
	}
	return cfg, decl
}

func authCodeCmd(args []string) {
	var opts oauthOptions
	flags := flag.NewFlagSet("auth-code", flag.ExitOnError)
	opts.addFlags(flags)
	opts.addSignInFlags(flags)
	redirectURL := flags.String("redirect-url", "", "Redirect URL")
	bootstrapFile := flags.String("bootstrap-file", "", "Override bootstrap file path")
	noOpen := flags.Bool("no-open", false, "Do not open the browser automatically")
	timeout := flags.Duration("timeout", 5*time.Minute, "How long to wait for the browser to come back")
	_ = flags.Parse(args)

	if opts.provider == "" || *redirectURL == "" {
		oauthUsage()
		os.Exit(2)
	}

	cfg, decl := loadProvider(opts)
	if decl.Flow != oauth.FlowAuthCode {
		fatal("oauth", fmt.Errorf("provider %q uses %s flow, not auth-code", decl.Provider, decl.Flow))
	}

	bootstrap, err := resolveBootstrap(cfg, decl, *bootstrapFile)
	if err != nil {
		fatal("oauth", err)
	}

	conf := &oauth2.Config{
		ClientID:     bootstrap.ClientID,
		ClientSecret: bootstrap.ClientSecret,
		Endpoint: oauth2.Endpoint{
			AuthURL:  decl.AuthorizeURL,
			TokenURL: decl.TokenURL,
		},
		RedirectURL: *redirectURL,
		Scopes:      strings.Fields(decl.Scope),
	}

	state, err := randomState(16)
	if err != nil {
		fatal("oauth", err)
	}

	verifier := oauth2.GenerateVerifier()
	authURL := conf.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.S256ChallengeOption(verifier))
	printAuthPrompt(opts.jsonOut, "Open this URL to authorize:", authURL, "")

	if !*noOpen {
		_ = openBrowser(authURL)
	}

	code, err := waitForAuthCode(*timeout, *redirectURL, state, opts.jsonOut)
	if err != nil {
		fatal("oauth", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	token, err := conf.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		fatal("oauth", err)
	}
	if token.RefreshToken == "" {
		fatal("oauth", fmt.Errorf("no refresh_token returned; check scope and redirect URL"))
	}

	output, err := saveSignIn(cfg, decl, bootstrap, token.RefreshToken, opts)
	if err != nil {
		fatal("oauth", err)
	}
	emitOAuthOutput(output, opts.jsonOut)
}

func deviceCmd(args []string) {
	var opts oauthOptions
	flags := flag.NewFlagSet("device", flag.ExitOnError)
	opts.addFlags(flags)
	opts.addSignInFlags(flags)
	bootstrapFile := flags.String("bootstrap-file", "", "Override bootstrap file path")
	noOpen := flags.Bool("no-open", false, "Do not open the browser automatically")
	timeout := flags.Duration("timeout", 5*time.Minute, "Timeout for device flow")
	_ = flags.Parse(args)

	if opts.provider == "" {
		oauthUsage()
		os.Exit(2)
	}

	cfg, decl := loadProvider(opts)
	if decl.Flow != oauth.FlowDevice {
		fatal("oauth", fmt.Errorf("provider %q uses %s flow, not device", decl.Provider, decl.Flow))
	}

	bootstrap, err := resolveBootstrap(cfg, decl, *bootstrapFile)
	if err != nil {
		fatal("oauth", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	authResp, err := deviceAuthorize(ctx, decl.DeviceAuthURL, bootstrap.ClientID, decl.Scope)
	if err != nil {
		fatal("oauth", err)
	}

	verifyURL := authResp.VerificationURIComplete
	if verifyURL == "" {
		verifyURL = authResp.VerificationURI
	}

	lines := []string{"Open this URL to authorize:", verifyURL}
	if authResp.UserCode != "" {
		lines = append(lines, fmt.Sprintf("User code: %s", authResp.UserCode))
	}
	lines = append(lines, "")
	printAuthPrompt(opts.jsonOut, lines...)

	if verifyURL != "" && !*noOpen {
		_ = openBrowser(verifyURL)
	}

	token, err := pollDeviceToken(ctx, decl.DeviceTokenURL, bootstrap, authResp)
	if err != nil {
		fatal("oauth", err)
	}

	output, err := saveSignIn(cfg, decl, bootstrap, token.RefreshToken, opts)
	if err != nil {
		fatal("oauth", err)
	}
	output.VerifyURL = verifyURL
	output.UserCode = authResp.UserCode
	emitOAuthOutput(output, opts.jsonOut)
}

func persistCmd(args []string) {
	var opts oauthOptions
	flags := flag.NewFlagSet("persist", flag.ExitOnError)
	opts.addFlags(flags)
	flags.StringVar(&opts.stateOut, "state", "", "Path to OAuth state file")
	_ = flags.Parse(args)

	if opts.provider == "" || opts.stateOut == "" {
		oauthUsage()
		os.Exit(2)
	}

	cfg, decl := loadProvider(opts)
	state, err := oauth.LoadState(opts.stateOut)
	if err != nil {
		fatal("oauth", err)
	}
	output, err := persistState(cfg, decl, state, opts)
	if err != nil {
		fatal("oauth", err)
	}
	output.Flow = "persist"
	emitOAuthOutput(output, opts.jsonOut)
}

// lookupDeclaration reads the declarations off empty plugins. Building the configured ones would
// refresh their tokens, and the running daemon would be left holding the rotated-out ones.
func lookupDeclaration(provider string) (oauth.Declaration, error) {
	declarations := []oauth.Declaration{
		tado.Plugin{}.OAuthDeclaration(),
		daikin.Plugin{}.OAuthDeclaration(),
		weheat.Plugin{}.OAuthDeclaration(),
	}
	available := make([]string, 0, len(declarations))
	for _, decl := range declarations {
		if decl.Provider == provider {
			return decl, nil
		}
		available = append(available, decl.Provider)
	}
	return oauth.Declaration{}, fmt.Errorf("unknown provider %q (available: %s)", provider, strings.Join(available, ", "))
}

func resolveBootstrap(cfg *configv1.Config, decl oauth.Declaration, override string) (oauth.Bootstrap, error) {
	if override != "" {
		return oauth.LoadBootstrap(override)
	}
	if decl.ClientID != "" {
		return oauth.Bootstrap{ClientID: decl.ClientID, ClientSecret: decl.ClientSecret}, nil
	}
	path := ""
	switch decl.Provider {
	case "tado":
		path = cfg.GetTado().GetBootstrapFile()
	case "daikin":
		path = cfg.GetDaikin().GetBootstrapFile()
	}
	if path == "" {
		return oauth.Bootstrap{}, fmt.Errorf("%s is not configured here; pass --bootstrap-file", decl.Provider)
	}
	return oauth.LoadBootstrap(path)
}

func waitForAuthCode(timeout time.Duration, redirectURL, state string, jsonOut bool) (string, error) {
	parsed, err := url.Parse(redirectURL)
	if err != nil {
		return "", fmt.Errorf("invalid redirect URL: %w", err)
	}

	if isLoopback(parsed.Hostname()) && parsed.Scheme == "http" && parsed.Host != "" {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		code, err := listenForAuthCode(ctx, parsed, state)
		if err == nil || ctx.Err() != nil {
			return code, err
		}
		printAuthPrompt(jsonOut, fmt.Sprintf("Warning: failed to listen for callback, falling back to manual paste: %v", err))
	}

	if jsonOut {
		fmt.Fprint(os.Stderr, "Paste the authorization code (or full redirect URL): ")
	} else {
		fmt.Print("Paste the authorization code (or full redirect URL): ")
	}
	return readCodeFromStdin()
}

func listenForAuthCode(ctx context.Context, redirect *url.URL, state string) (string, error) {
	codeCh := make(chan string, 1)
	errCh := make(chan error, 1)

	srv := &http.Server{
		Addr: redirect.Host,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if redirect.Path != "" && r.URL.Path != redirect.Path {
				http.NotFound(w, r)
				return
			}
			query := r.URL.Query()
			if errStr := query.Get("error"); errStr != "" {
				errCh <- fmt.Errorf("authorization error: %s", errStr)
				_, _ = w.Write([]byte("Authorization failed. You can close this window."))
				return
			}
			if got := query.Get("state"); got != "" && got != state {
				errCh <- fmt.Errorf("state mismatch")
				_, _ = w.Write([]byte("State mismatch. You can close this window."))
				return
			}
			code := query.Get("code")
			if code == "" {
				errCh <- fmt.Errorf("missing code in callback")
				_, _ = w.Write([]byte("Missing authorization code. You can close this window."))
				return
			}
			codeCh <- code
			_, _ = w.Write([]byte("Authorization received. You can close this window."))
		}),
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && !strings.Contains(err.Error(), "Server closed") {
			errCh <- err
		}
	}()
	defer func() {
		_ = srv.Close()
	}()

	select {
	case <-ctx.Done():
		return "", fmt.Errorf("authorization timed out")
	case err := <-errCh:
		return "", err
	case code := <-codeCh:
		return code, nil
	}
}

var codeParam = regexp.MustCompile(`[?&]code=([^&#]+)`)

func readCodeFromStdin() (string, error) {
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return "", fmt.Errorf("no code provided")
	}

	// The code can sit inside another URL's query, as on Home Assistant's redirect page.
	if unescaped, err := url.QueryUnescape(line); err == nil {
		if match := codeParam.FindStringSubmatch(unescaped); match != nil {
			return match[1], nil
		}
	}

	return line, nil
}

type deviceAuthResponse struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

type deviceTokenResponse struct {
	RefreshToken     string `json:"refresh_token"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

func deviceAuthorize(ctx context.Context, endpoint, clientID, scope string) (deviceAuthResponse, error) {
	form := url.Values{
		"client_id": {clientID},
		"scope":     {scope},
	}
	var resp deviceAuthResponse
	if err := postForm(ctx, endpoint, form, &resp); err != nil {
		return deviceAuthResponse{}, err
	}
	if resp.DeviceCode == "" {
		return deviceAuthResponse{}, fmt.Errorf("device authorization missing device_code")
	}
	if resp.Interval == 0 {
		resp.Interval = 5
	}
	if resp.ExpiresIn == 0 {
		resp.ExpiresIn = 300
	}
	return resp, nil
}

func pollDeviceToken(ctx context.Context, endpoint string, bootstrap oauth.Bootstrap, auth deviceAuthResponse) (deviceTokenResponse, error) {
	start := time.Now()
	for {
		if time.Since(start) > time.Duration(auth.ExpiresIn)*time.Second {
			return deviceTokenResponse{}, fmt.Errorf("device authorization timed out")
		}

		form := url.Values{
			"client_id":   {bootstrap.ClientID},
			"device_code": {auth.DeviceCode},
			"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		}
		if bootstrap.ClientSecret != "" {
			form["client_secret"] = []string{bootstrap.ClientSecret}
		}

		var token deviceTokenResponse
		err := postForm(ctx, endpoint, form, &token)
		if err != nil {
			return deviceTokenResponse{}, err
		}
		if token.Error == "" && token.RefreshToken != "" {
			return token, nil
		}
		switch token.Error {
		case "authorization_pending":
			time.Sleep(time.Duration(auth.Interval) * time.Second)
			continue
		case "slow_down":
			time.Sleep(time.Duration(auth.Interval+2) * time.Second)
			continue
		default:
			if token.Error != "" {
				return deviceTokenResponse{}, fmt.Errorf("device token error: %s", strings.TrimSpace(token.Error+" "+token.ErrorDescription))
			}
			return deviceTokenResponse{}, fmt.Errorf("device token missing refresh_token")
		}
	}
}

func postForm(ctx context.Context, endpoint string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		if _, ok := out.(*deviceTokenResponse); ok {
			if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
				return fmt.Errorf("oauth http %d", resp.StatusCode)
			}
			return nil
		}

		var body deviceTokenResponse
		if err := json.NewDecoder(resp.Body).Decode(&body); err == nil && body.Error != "" {
			return fmt.Errorf("oauth error %d: %s", resp.StatusCode, body.Error)
		}
		return fmt.Errorf("oauth http %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func openBrowser(target string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", target).Start()
	case "linux":
		return exec.Command("xdg-open", target).Start()
	default:
		return nil
	}
}

func randomState(length int) (string, error) {
	buf := make([]byte, length)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

type oauthOutput struct {
	Provider      string `json:"provider"`
	Flow          string `json:"flow"`
	VerifyURL     string `json:"verify_url,omitempty"`
	UserCode      string `json:"user_code,omitempty"`
	StatePath     string `json:"state_path,omitempty"`
	StateOut      string `json:"state_out,omitempty"`
	BlobPersisted bool   `json:"blob_persisted,omitempty"`
	RefreshToken  string `json:"refresh_token,omitempty"`
}

// saveSignIn keeps a recovery copy of a new sign-in, then persists it.
func saveSignIn(cfg *configv1.Config, decl oauth.Declaration, bootstrap oauth.Bootstrap, refreshToken string, opts oauthOptions) (oauthOutput, error) {
	state := oauth.State{
		SchemaVersion: oauth.SchemaVersion,
		ClientID:      bootstrap.ClientID,
		ClientSecret:  bootstrap.ClientSecret,
		RefreshToken:  refreshToken,
		Scope:         decl.Scope,
	}
	if opts.stateOut == "" {
		name := fmt.Sprintf("gohome-oauth-%s-%s.json", decl.Provider, time.Now().UTC().Format("20060102-150405"))
		opts.stateOut = filepath.Join(os.TempDir(), name)
	}
	if err := oauth.WriteState(opts.stateOut, state); err != nil {
		return oauthOutput{}, err
	}
	output, err := persistState(cfg, decl, state, opts)
	if err != nil {
		return output, fmt.Errorf("%w; the sign-in is kept in %s, retry with: gohome oauth persist --provider %s --state %s", err, opts.stateOut, decl.Provider, opts.stateOut)
	}
	output.Flow = strings.ReplaceAll(decl.Flow, "_", "-")
	return output, nil
}

// persistState writes the state file the daemon reads and mirrors it to the blob store.
func persistState(cfg *configv1.Config, decl oauth.Declaration, state oauth.State, opts oauthOptions) (oauthOutput, error) {
	output := oauthOutput{Provider: decl.Provider, StateOut: opts.stateOut}
	statePath := opts.statePath
	if statePath == "" {
		statePath = decl.StatePath
	}
	if err := oauth.WriteState(statePath, state); err != nil {
		return output, err
	}
	output.StatePath = statePath

	if !opts.skipBlob {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := saveStateToBlob(ctx, cfg.Oauth, decl.Provider, state); err != nil {
			return output, err
		}
		output.BlobPersisted = true
	}

	if opts.printToken {
		output.RefreshToken = state.RefreshToken
	}
	if opts.cleanup {
		if err := os.Remove(opts.stateOut); err != nil {
			fmt.Fprintf(os.Stderr, "oauth: cleanup failed: %v\n", err)
		}
	}
	return output, nil
}

func saveStateToBlob(ctx context.Context, cfg *configv1.OAuthConfig, provider string, state oauth.State) error {
	store, err := oauth.NewS3Store(cfg)
	if err != nil {
		return err
	}
	payload, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return store.Save(ctx, provider, payload)
}

func emitOAuthOutput(output oauthOutput, jsonOut bool) {
	if jsonOut {
		payload, err := json.MarshalIndent(output, "", "  ")
		if err != nil {
			fatal("oauth", err)
		}
		fmt.Fprintln(os.Stdout, string(payload))
		return
	}

	fmt.Printf("State file: %s\n", output.StatePath)
	fmt.Printf("Temp state file: %s\n", output.StateOut)
	fmt.Printf("Blob persisted: %t\n", output.BlobPersisted)
	if output.RefreshToken != "" {
		fmt.Printf("Refresh token: %s\n", output.RefreshToken)
	}
}

func printAuthPrompt(jsonOut bool, lines ...string) {
	out := os.Stdout
	if jsonOut {
		out = os.Stderr
	}
	for _, line := range lines {
		fmt.Fprintln(out, line)
	}
}

func fatal(action string, err error) {
	fmt.Fprintf(os.Stderr, "%s: %v\n", action, err)
	os.Exit(1)
}
