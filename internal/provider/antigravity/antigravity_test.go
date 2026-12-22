package antigravity

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
)

func TestParseServerArgs(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		wantOK bool
		want   serverInfo
	}{
		{
			name: "antigravity ide flags",
			args: []string{
				"/usr/share/antigravity/bin/language_server_linux_x64",
				"--app_data_dir", "antigravity",
				"--csrf_token", "tok-123",
				"--extension_server_port", "42100",
			},
			wantOK: true,
			want:   serverInfo{PID: 42, CSRFToken: "tok-123", ExtensionPort: 42100},
		},
		{
			name: "equals syntax and cli dir",
			args: []string{
				"/opt/bin/language_server_macos_arm",
				"--app_data_dir=antigravity-cli",
				"--csrf_token=tok-eq",
				"--extension_server_port=51234",
			},
			wantOK: true,
			want:   serverInfo{PID: 42, CSRFToken: "tok-eq", ExtensionPort: 51234},
		},
		{
			name:   "standalone agy cli skipped by language_server matcher",
			args:   []string{"agy"},
			wantOK: false,
		},
		{
			name: "other codeium server rejected",
			args: []string{
				"/usr/local/bin/language_server_linux_x64",
				"--app_data_dir", "windsurf",
				"--csrf_token", "other-tok",
			},
			wantOK: false,
		},
		{
			name: "unrelated process rejected",
			args: []string{
				"/usr/bin/node",
				"--app_data_dir", "antigravity",
			},
			wantOK: false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := parseServerArgs(42, c.args)
			if ok != c.wantOK {
				t.Fatalf("ok = %v, want %v (got %+v)", ok, c.wantOK, got)
			}
			if ok && !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestParsePSOutputWithSpacesInMacOSPath(t *testing.T) {
	ps := `
  101 /usr/sbin/syslogd
  884 /Applications/Antigravity IDE.app/Contents/Resources/app/extensions/antigravity/bin/language_server_macos_arm --csrf_token mac-tok --extension_server_port 44001 --app_data_dir antigravity
  905 agy
  910 /Applications/Windsurf.app/Contents/bin/language_server_macos_arm --csrf_token ws-tok --app_data_dir windsurf
`
	got := parsePSOutput(ps)
	if len(got) != 1 {
		t.Fatalf("got %d servers, want 1: %+v", len(got), got)
	}
	want := serverInfo{PID: 884, CSRFToken: "mac-tok", ExtensionPort: 44001}
	if !reflect.DeepEqual(got[0], want) {
		t.Errorf("server = %+v, want %+v", got[0], want)
	}
}

func TestParseLsofOutput(t *testing.T) {
	lsof := `COMMAND     PID USER   FD   TYPE DEVICE SIZE/OFF NODE NAME
language_   884  dev   12u  IPv4 0x1234      0t0  TCP 127.0.0.1:44002 (LISTEN)
language_   884  dev   13u  IPv6 0x1235      0t0  TCP [::1]:44001 (LISTEN)
language_   884  dev   14u  IPv4 0x1236      0t0  TCP 192.168.1.5:8080 (LISTEN)
language_   884  dev   15u  IPv4 0x1237      0t0  TCP 127.0.0.1:44002->127.0.0.1:59999 (ESTABLISHED)
`
	got := parseLsofOutput(lsof)
	want := []int{44001, 44002}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ports = %v, want %v", got, want)
	}
}

func TestParseProcNetTCP(t *testing.T) {
	// 0xA474 = 42100, 0xA475 = 42101, 0x1F90 = 8080
	tcp := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:A474 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 90001 1 00000000 100 0 0 10 0
   1: 0100007F:A475 0100007F:9999 01 00000000:00000000 00:00000000 00000000  1000        0 90002 1 00000000 100 0 0 10 0
   2: 00000000:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 99999 1 00000000 100 0 0 10 0
`
	inodes := map[string]bool{"90001": true, "90002": true}
	got := parseProcNetTCP(tcp, inodes)
	want := []int{42100}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ports = %v, want %v", got, want)
	}
}

func TestDiscoverServersFromFakeProc(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux /proc discovery test")
	}
	procRoot := t.TempDir()
	pidDir := filepath.Join(procRoot, "12345")
	fdDir := filepath.Join(pidDir, "fd")
	netDir := filepath.Join(pidDir, "net")
	for _, d := range []string{fdDir, netDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cmdline := "/opt/antigravity/language_server_linux_x64\x00--app_data_dir\x00antigravity\x00--csrf_token\x00proc-tok\x00--extension_server_port\x0042101\x00"
	if err := os.WriteFile(filepath.Join(pidDir, "cmdline"), []byte(cmdline), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("socket:[77777]", filepath.Join(fdDir, "3")); err != nil {
		t.Fatal(err)
	}
	tcp := "  sl local_address rem_address st tx_queue rx_queue tr tm->when retrnsmt uid timeout inode\n" +
		"   0: 0100007F:A474 00000000:0000 0A 00000000:00000000 00:00000000 00000000 1000 0 77777\n"
	if err := os.WriteFile(filepath.Join(netDir, "tcp"), []byte(tcp), 0o600); err != nil {
		t.Fatal(err)
	}

	got := discoverServersFromProc(context.Background(), procRoot)
	if len(got) != 1 {
		t.Fatalf("got %d servers, want 1: %+v", len(got), got)
	}
	want := serverInfo{PID: 12345, CSRFToken: "proc-tok", ExtensionPort: 42101, Ports: []int{42100}}
	if !reflect.DeepEqual(got[0], want) {
		t.Errorf("server = %+v, want %+v", got[0], want)
	}
}

func noAgyCLI(context.Context) ([]byte, error) {
	return nil, exec.ErrNotFound
}

func TestFetchFromAgyCLIJSONFixture(t *testing.T) {
	// Live capture from `agy -p /usage --output-format json` (agy 1.5.16).
	const fixture = `{"conversation_id":"","status":"SUCCESS","response":"Gemini Models\tWeekly Limit Remaining\t98%\t2026-12-01T08:35:13Z\n","duration_seconds":0,"num_turns":0,"usage":{"input_tokens":0,"output_tokens":0,"thinking_tokens":0,"cache_read_tokens":0,"total_tokens":0},"command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.9845162630081177,"reset_time":"2026-12-01T08:35:13Z"},{"id":"gemini-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":0.9380651712417603,"reset_time":"2026-11-24T13:35:13Z"}]},{"name":"Claude and GPT models","buckets":[{"id":"3p-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":1,"reset_time":"2026-12-01T09:01:50Z"},{"id":"3p-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":1,"reset_time":"2026-11-24T14:01:50Z"}]}]}}}`

	now := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".gemini", "antigravity-cli"), 0o700); err != nil {
		t.Fatal(err)
	}

	p := Provider{
		runCLI: func(context.Context) ([]byte, error) { return []byte(fixture), nil },
		probe: func(context.Context) []serverInfo {
			t.Fatal("should not probe language server when agy CLI succeeds")
			return nil
		},
	}
	env := engine.Env{CredentialRoot: root, Now: func() time.Time { return now }}
	snap, err := p.Discover(env)[0].Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if snap.ProviderID != "antigravity" || !snap.FetchedAt.Equal(now) {
		t.Fatalf("header = %+v", snap)
	}
	mustTS := func(s string) time.Time {
		ts, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return ts
	}
	want := []engine.Window{
		{Label: "Gemini (weekly)", Percent: 1.5, ResetsAt: mustTS("2026-12-01T08:35:13Z"), Severity: "normal"},
		{Label: "Gemini (5h)", Percent: 6.2, ResetsAt: mustTS("2026-11-24T13:35:13Z"), Severity: "normal"},
		{Label: "Claude/GPT (weekly)", Percent: 0, ResetsAt: mustTS("2026-12-01T09:01:50Z"), Severity: "normal"},
		{Label: "Claude/GPT (5h)", Percent: 0, ResetsAt: mustTS("2026-11-24T14:01:50Z"), Severity: "normal"},
	}
	if len(snap.Windows) != len(want) {
		t.Fatalf("got %d windows, want %d: %+v", len(snap.Windows), len(want), snap.Windows)
	}
	for i := range want {
		got := snap.Windows[i]
		if got.Label != want[i].Label || got.Percent != want[i].Percent || !got.ResetsAt.Equal(want[i].ResetsAt) || got.Severity != want[i].Severity {
			t.Errorf("window %d = %+v, want %+v", i, got, want[i])
		}
	}
}

func TestFetchAgyCLIUnauthenticatedReportsTokenExpired(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".gemini", "antigravity-cli"), 0o700); err != nil {
		t.Fatal(err)
	}
	p := Provider{
		runCLI: func(context.Context) ([]byte, error) {
			return nil, errors.New("not logged in — run agy to sign in")
		},
		probe: func(context.Context) []serverInfo { return nil },
	}
	_, err := p.Discover(engine.Env{CredentialRoot: root})[0].Fetch(context.Background())
	var unavail *engine.Unavailable
	if !errors.As(err, &unavail) || unavail.Reason != engine.ReasonTokenExpired || unavail.CLI != "agy" {
		t.Fatalf("err = %v, want Unavailable token_expired via agy", err)
	}
}

func TestFetchNotRunningReportsTypedUnavailable(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".gemini", "antigravity"), 0o700); err != nil {
		t.Fatal(err)
	}
	p := Provider{
		runCLI: noAgyCLI,
		probe:  func(context.Context) []serverInfo { return nil },
	}
	env := engine.Env{CredentialRoot: root}
	accounts := p.Discover(env)
	if len(accounts) != 1 {
		t.Fatalf("discovered %d accounts, want 1", len(accounts))
	}
	_, err := accounts[0].Fetch(context.Background())
	var unavail *engine.Unavailable
	if !errors.As(err, &unavail) {
		t.Fatalf("err = %v, want *engine.Unavailable", err)
	}
	if unavail.Reason != engine.ReasonNotRunning || unavail.CLI != "agy" {
		t.Errorf("Unavailable = %+v, want ReasonNotRunning / agy", unavail)
	}
}

func TestFetchProbesSelfSignedHTTPSWithCSRFToken(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	var gotCSRF, gotConnect string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCSRF = r.Header.Get("X-Codeium-Csrf-Token")
		gotConnect = r.Header.Get("Connect-Protocol-Version")
		if r.URL.Path != getUserStatusPath {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{
			"userStatus": {
				"email": "dev@example.com",
				"userTier": {"name": "Google AI Ultra"},
				"cascadeModelConfigData": {
					"clientModelConfigs": [
						{"label": "Gemini 3.1 Pro (High)", "quotaInfo": {"remainingFraction": 0.75, "resetTime": "2026-11-24T17:00:00Z"}}
					]
				}
			}
		}`))
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".gemini", "antigravity-cli"), 0o700); err != nil {
		t.Fatal(err)
	}

	p := Provider{
		runCLI: noAgyCLI,
		probe: func(context.Context) []serverInfo {
			return []serverInfo{{PID: 99, CSRFToken: "secret-csrf", Ports: []int{port}}}
		},
	}
	env := engine.Env{
		CredentialRoot: root,
		Now:            func() time.Time { return now },
	}
	accounts := p.Discover(env)
	if len(accounts) != 1 {
		t.Fatalf("discovered %d accounts, want 1", len(accounts))
	}
	snap, err := accounts[0].Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if gotCSRF != "secret-csrf" {
		t.Errorf("X-Codeium-Csrf-Token = %q, want secret-csrf", gotCSRF)
	}
	if gotConnect != "1" {
		t.Errorf("Connect-Protocol-Version = %q, want 1", gotConnect)
	}
	if snap.Plan != "Google AI Ultra" || snap.AccountLabel != "dev@example.com" {
		t.Errorf("snapshot header = plan %q label %q", snap.Plan, snap.AccountLabel)
	}
	if len(snap.Windows) != 1 || snap.Windows[0].Label != "Gemini 3.1 Pro" || snap.Windows[0].Percent != 25 {
		t.Errorf("windows = %+v", snap.Windows)
	}
}

func TestFetchTriesAllCandidatePortsWhenFirstRejects(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	rejectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer rejectSrv.Close()

	okSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"userStatus": {
				"email": "cli@example.com",
				"userTier": {"name": "Google AI Pro"},
				"cascadeModelConfigData": {
					"clientModelConfigs": [
						{"label": "Gemini 3 Pro", "quotaInfo": {"remainingFraction": 0.9, "resetTime": "2026-11-24T17:00:00Z"}}
					]
				}
			}
		}`))
	}))
	defer okSrv.Close()

	portOf := func(raw string) int {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		p, err := strconv.Atoi(u.Port())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".gemini", "antigravity-cli"), 0o700); err != nil {
		t.Fatal(err)
	}

	p := Provider{
		runCLI: noAgyCLI,
		probe: func(context.Context) []serverInfo {
			return []serverInfo{{PID: 2771016, Ports: []int{portOf(rejectSrv.URL), portOf(okSrv.URL)}}}
		},
	}
	env := engine.Env{
		CredentialRoot: root,
		Now:            func() time.Time { return now },
	}
	snap, err := p.Discover(env)[0].Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if snap.AccountLabel != "cli@example.com" || len(snap.Windows) != 1 || snap.Windows[0].Percent != 10 {
		t.Errorf("snap = %+v", snap)
	}
}
