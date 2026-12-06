package backend

import (
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"
)

func isolateVKConfigDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("VK_COOKIES", "")
}

func TestParseVKSessionInputNormalizesCookieHeader(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"raw header", "remixsid=abcdefghijklmnop; p=42", "remixsid=abcdefghijklmnop; p=42"},
		{"cookie prefix", "Cookie: remixsid=abcdefghijklmnop; p=42", "remixsid=abcdefghijklmnop; p=42"},
		{"deleted pair", "remixsid=abcdefghijklmnop; p=1; p=DELETED", "remixsid=abcdefghijklmnop"},
		{"duplicate keeps last", "remixsid=oldoldoldold; remixsid=abcdefghijklmnop", "remixsid=abcdefghijklmnop"},
		{"spaces", " remixsid = abcdefghijklmnop ; p = 1 ", "remixsid=abcdefghijklmnop; p=1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseVKSessionInput(tt.raw)
			if err != nil {
				t.Fatalf("parseVKSessionInput(%q): %v", tt.raw, err)
			}
			if got.Cookies != tt.want {
				t.Fatalf("cookies = %q, want %q", got.Cookies, tt.want)
			}
		})
	}
}

func TestParseVKSessionInputAcceptsCoreJSON(t *testing.T) {
	got, err := parseVKSessionInput(`{"cookies":"remixsid=abcdefghijklmnop; p=1","ua":"Custom UA"}`)
	if err != nil {
		t.Fatal(err)
	}
	if got.Cookies != "remixsid=abcdefghijklmnop; p=1" || got.UserAgent != "Custom UA" {
		t.Fatalf("unexpected session: %+v", got)
	}
}

func TestParseVKSessionInputRejectsEmptyAndMalformed(t *testing.T) {
	for _, raw := range []string{"", "Cookie:", ";;", "{not json"} {
		if _, err := parseVKSessionInput(raw); !errors.Is(err, ErrVKSessionInvalid) {
			t.Fatalf("parseVKSessionInput(%q) err = %v, want ErrVKSessionInvalid", raw, err)
		}
	}
}

func TestSaveVKSessionRequiresAuthorizedRemixsid(t *testing.T) {
	isolateVKConfigDir(t)
	err := saveVKSession("p=1; remixnsid=guest", "")
	if !errors.Is(err, ErrVKSessionInvalid) {
		t.Fatalf("saveVKSession() err = %v, want ErrVKSessionInvalid", err)
	}
	if status := getVKSessionStatus(); status.Configured || status.Authorized {
		t.Fatalf("invalid session was saved: %+v", status)
	}
}

func TestSaveAndClearVKSession(t *testing.T) {
	isolateVKConfigDir(t)

	err := saveVKSession("remixsid=abcdefghijklmnop; p=42", "Custom UA")
	if err != nil {
		t.Fatal(err)
	}
	status := getVKSessionStatus()
	if !status.Configured || !status.Authorized || status.CookieCount != 2 || !status.HasUserAgent {
		t.Fatalf("unexpected status after save: %+v", status)
	}
	if status.UpdatedAt == "" {
		t.Fatal("UpdatedAt is empty")
	}

	path := vkSessionPath()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("session file: %v", err)
	}
	if fi.Mode().Perm()&0o077 != 0 && runtime.GOOS != "windows" {
		t.Fatalf("session file permissions = %o, want 0600", fi.Mode().Perm())
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"cookies"`) || !strings.Contains(string(b), `"ua"`) {
		t.Fatalf("unexpected session JSON: %s", b)
	}
	if got := vkCookiesFileArg(); got != path {
		t.Fatalf("vkCookiesFileArg() = %q, want %q", got, path)
	}
	if !vkSessionUsable() {
		t.Fatal("vkSessionUsable() = false after save")
	}

	if err := clearVKSession(); err != nil {
		t.Fatal(err)
	}
	if status := getVKSessionStatus(); status.Configured || status.Authorized {
		t.Fatalf("status after clear: %+v", status)
	}
	if vkSessionUsable() {
		t.Fatal("vkSessionUsable() = true after clear")
	}
}

func TestVKSessionFromEnvironmentRequiresRemixsid(t *testing.T) {
	isolateVKConfigDir(t)

	t.Setenv("VK_COOKIES", "p=1")
	if status := getVKSessionStatus(); !status.EnvConfigured || status.Authorized {
		t.Fatalf("invalid VK_COOKIES status: %+v", status)
	}
	if vkSessionUsable() {
		t.Fatal("vkSessionUsable() = true for invalid VK_COOKIES")
	}

	t.Setenv("VK_COOKIES", "remixsid=abcdefghijklmnop; p=1")
	if status := getVKSessionStatus(); !status.EnvConfigured || !status.Authorized || status.CookieCount != 2 {
		t.Fatalf("valid VK_COOKIES status: %+v", status)
	}
	if !vkSessionUsable() {
		t.Fatal("vkSessionUsable() = false for valid VK_COOKIES")
	}
}

func TestVKAuthFailureMarkers(t *testing.T) {
	tests := []struct {
		line string
		want error
	}{
		{"2026/12/06 [ERROR] сессия VK не найдена: задайте VK_COOKIES", ErrVKSessionMissing},
		{"fatal: VK_SESSION_REQUIRED", ErrVKSessionMissing},
		{"2026/12/06 [ERROR] сессия VK истекла или отклонена", ErrVKSessionExpired},
		{"[STREAM 1] [VK Auth] VK session rejected by login.vk.ru", ErrVKSessionExpired},
		{"fatal: VK_SESSION_EXPIRED", ErrVKSessionExpired},
	}
	for _, tt := range tests {
		got, _ := vkAuthFailure(strings.ToLower(tt.line))
		if !errors.Is(got, tt.want) {
			t.Fatalf("vkAuthFailure(%q) = %v, want %v", tt.line, got, tt.want)
		}
	}
	if got, _ := vkAuthFailure("turn allocation up"); got != nil {
		t.Fatalf("ordinary log line classified as VK failure: %v", got)
	}
}

// Lines captured from the real v5.1.1 client when VK rejects the web session.
func TestVKAuthFailureRealCoreLines(t *testing.T) {
	expired := []string{
		"2026/12/06 21:45:59 [WARN] [STREAM 1] [VK Auth] VK session rejected by login.vk.ru",
		"VK_SESSION_EXPIRED",
		"2026/12/06 21:45:59 [ERROR] сессия VK истекла или отклонена - обновите куки через VK_COOKIES или -vk-cookies-file: tcprelay: fatal error: get TURN creds: provider fatal: no streams alive",
	}
	for _, line := range expired {
		got, _ := vkAuthFailure(strings.ToLower(line))
		if !errors.Is(got, ErrVKSessionExpired) {
			t.Fatalf("vkAuthFailure(%q) = %v, want ErrVKSessionExpired", line, got)
		}
		if !safeFreeTurnLogLine(line) {
			t.Fatalf("fatal VK line hidden from logs: %q", line)
		}
	}

	missing := "[ERROR] сессия VK не найдена: задайте переменную окружения VK_COOKIES или флаг -vk-cookies-file (куки из браузера с vk.ru)"
	if got, _ := vkAuthFailure(strings.ToLower(missing)); !errors.Is(got, ErrVKSessionMissing) {
		t.Fatalf("vkAuthFailure(missing) = %v, want ErrVKSessionMissing", got)
	}
}

func TestFreeTurnReadyLineWithSessionUUIDPrefix(t *testing.T) {
	line := "2026/12/06 21:45:58 [INFO] [session=a1e5c0d0-dbf8-40d2-a086-ffb89878fbbb] [session 1] connected (active: 1)"
	if !isFreeTurnReadyLine(line) {
		t.Fatalf("real TCP readiness line not recognised: %q", line)
	}
	pool := "2026/12/06 21:45:58 [INFO] [session=a1e5c0d0] TCP mode: pool serving traffic (active: 10)"
	if !isFreeTurnReadyLine(pool) {
		t.Fatalf("real TCP pool line not recognised: %q", pool)
	}
	ip := "2026/12/06 21:45:58 [INFO] [session=a1e5c0d0] [session 1] TURN server IP: 91.231.135.171"
	if got := freeTurnServerIP(ip); got != "91.231.135.171" {
		t.Fatalf("freeTurnServerIP(real line) = %q", got)
	}
}

func TestBuildFreeTurnArgsIncludesVKProvider(t *testing.T) {
	isolateVKConfigDir(t)
	profile := &ProfileData{
		PeerAddr:  "203.0.113.1:3478",
		Transport: "tcp",
		Links:     "https://vk.ru/call/join/token",
	}
	args := buildFreeTurnArgs(ConnectParams{}, profile, freeTurnModeTCP)
	assertArgPair(t, args, "-provider", freeTurnProviderVK)
	assertArgPair(t, args, "-platform", "desktop")
	for _, arg := range args {
		if arg == "-vk-cookies-file" {
			t.Fatalf("unexpected -vk-cookies-file without a saved session: %v", args)
		}
	}
}

func TestEnsureFreeTurnProviderReady(t *testing.T) {
	isolateVKConfigDir(t)
	profile := &ProfileData{PeerAddr: "203.0.113.1:3478", Links: "https://vk.ru/call/join/token"}
	if err := ensureFreeTurnProviderReady(profile, freeTurnProviderVK); !errors.Is(err, ErrVKSessionMissing) {
		t.Fatalf("err = %v, want ErrVKSessionMissing", err)
	}

	profile.Links = ""
	if err := ensureFreeTurnProviderReady(profile, freeTurnProviderVK); err == nil || errors.Is(err, ErrVKSessionMissing) {
		t.Fatalf("err = %v, want missing-link error", err)
	}

	if err := saveVKSession("remixsid=abcdefghijklmnop", ""); err != nil {
		t.Fatal(err)
	}
	profile.Links = "https://vk.ru/call/join/token"
	if err := ensureFreeTurnProviderReady(profile, freeTurnProviderVK); err != nil {
		t.Fatalf("ready session rejected: %v", err)
	}
}
