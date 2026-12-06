package backend

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const vkSessionFileName = "vk-session.json"

var (
	// ErrVKSessionMissing means no usable VK web session was supplied.
	ErrVKSessionMissing = errors.New("сессия VK не найдена")
	// ErrVKSessionExpired means VK rejected the stored web session.
	ErrVKSessionExpired = errors.New("сессия VK истекла")
	// ErrVKSessionInvalid means the pasted cookie header cannot be used.
	ErrVKSessionInvalid = errors.New("некорректные куки VK")
)

// VKSessionStatus describes the saved VK web session without exposing secrets.
type VKSessionStatus struct {
	Configured    bool   `json:"configured"`
	Authorized    bool   `json:"authorized"`
	EnvConfigured bool   `json:"envConfigured"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
	CookieCount   int    `json:"cookieCount"`
	HasUserAgent  bool   `json:"hasUserAgent"`
}

type vkSessionData struct {
	Cookies   string `json:"cookies"`
	UserAgent string `json:"ua,omitempty"`
}

func (a *App) GetVKSessionStatus() VKSessionStatus {
	return getVKSessionStatus()
}

func (a *App) SaveVKSession(cookies, userAgent string) error {
	return saveVKSession(cookies, userAgent)
}

func (a *App) ClearVKSession() error {
	return clearVKSession()
}

func vkSessionPath() string {
	return filepath.Join(configDir(), vkSessionFileName)
}

func getVKSessionStatus() VKSessionStatus {
	status := VKSessionStatus{}
	if env := strings.TrimSpace(os.Getenv("VK_COOKIES")); env != "" {
		status.EnvConfigured = true
		if data, err := parseVKSessionInput(env); err == nil && hasAuthorizedVKCookie(data.Cookies) {
			status.Authorized = true
			status.CookieCount = countVKCookies(data.Cookies)
		}
	}

	path := vkSessionPath()
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() {
		return status
	}
	status.Configured = true
	status.UpdatedAt = fi.ModTime().Format("2006-01-02 15:04")

	data, err := readVKSessionFile(path)
	if err != nil {
		return status
	}
	status.CookieCount = countVKCookies(data.Cookies)
	status.HasUserAgent = strings.TrimSpace(data.UserAgent) != ""
	status.Authorized = status.Authorized || hasAuthorizedVKCookie(data.Cookies)
	return status
}

func saveVKSession(cookies, userAgent string) error {
	data, err := parseVKSessionInput(cookies)
	if err != nil {
		return err
	}
	ua := strings.TrimSpace(userAgent)
	if ua != "" {
		if strings.ContainsAny(ua, "\r\n") {
			return fmt.Errorf("%w: User-Agent содержит перевод строки", ErrVKSessionInvalid)
		}
		data.UserAgent = ua
	}
	if !hasAuthorizedVKCookie(data.Cookies) {
		return fmt.Errorf("%w: не найден remixsid — скопируйте заголовок Cookie с vk.ru после входа", ErrVKSessionInvalid)
	}
	return writeVKSessionFile(vkSessionPath(), data)
}

func clearVKSession() error {
	err := os.Remove(vkSessionPath())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// parseVKSessionInput accepts either a raw Cookie header, a "Cookie:" prefix,
// or the JSON form used by the core: {"cookies":"...","ua":"..."}.
func parseVKSessionInput(raw string) (vkSessionData, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return vkSessionData{}, fmt.Errorf("%w: пустое значение", ErrVKSessionInvalid)
	}

	var data vkSessionData
	if strings.HasPrefix(trimmed, "{") {
		if err := json.Unmarshal([]byte(trimmed), &data); err != nil {
			return vkSessionData{}, fmt.Errorf("%w: ожидается JSON vk_session.json или заголовок Cookie", ErrVKSessionInvalid)
		}
	} else {
		data.Cookies = strings.TrimSpace(strings.TrimPrefix(trimmed, "Cookie:"))
	}

	cookies, err := normalizeVKCookies(data.Cookies)
	if err != nil {
		return vkSessionData{}, err
	}
	data.Cookies = cookies

	ua := strings.TrimSpace(data.UserAgent)
	if strings.ContainsAny(ua, "\r\n") {
		return vkSessionData{}, fmt.Errorf("%w: User-Agent содержит перевод строки", ErrVKSessionInvalid)
	}
	data.UserAgent = ua
	return data, nil
}

// normalizeVKCookies drops malformed pairs and DELETED values while preserving
// the original order and cookie names. The core re-parses this header itself.
func normalizeVKCookies(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "Cookie:"))
	if raw == "" {
		return "", fmt.Errorf("%w: пустой заголовок Cookie", ErrVKSessionInvalid)
	}

	type cookiePair struct {
		name  string
		value string
	}
	var order []string
	values := make(map[string]cookiePair)
	for _, part := range strings.Split(raw, ";") {
		if strings.ContainsAny(part, "\r\n") {
			continue
		}
		name, value, ok := strings.Cut(part, "=")
		name = strings.TrimSpace(name)
		value = strings.TrimSpace(value)
		if !ok || name == "" {
			continue
		}
		key := strings.ToLower(name)
		if strings.EqualFold(value, "DELETED") {
			delete(values, key)
			continue
		}
		if _, exists := values[key]; !exists {
			order = append(order, key)
		}
		values[key] = cookiePair{name: name, value: value}
	}
	if len(values) == 0 {
		return "", fmt.Errorf("%w: не найдено ни одной пары name=value", ErrVKSessionInvalid)
	}

	parts := make([]string, 0, len(values))
	for _, key := range order {
		if pair, ok := values[key]; ok {
			parts = append(parts, pair.name+"="+pair.value)
		}
	}
	return strings.Join(parts, "; "), nil
}

func hasAuthorizedVKCookie(header string) bool {
	for _, part := range strings.Split(header, ";") {
		name, value, ok := strings.Cut(part, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(name), "remixsid") {
			continue
		}
		value = strings.TrimSpace(value)
		return len(value) >= 10 && !strings.EqualFold(value, "DELETED")
	}
	return false
}

func countVKCookies(header string) int {
	count := 0
	for _, part := range strings.Split(header, ";") {
		name, _, ok := strings.Cut(part, "=")
		if ok && strings.TrimSpace(name) != "" {
			count++
		}
	}
	return count
}

func readVKSessionFile(path string) (vkSessionData, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return vkSessionData{}, err
	}
	return parseVKSessionInput(string(b))
}

func writeVKSessionFile(path string, data vkSessionData) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), vkSessionFileName+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// vkSessionUsable reports whether the core can authenticate with the configured
// session file or the VK_COOKIES environment fallback.
func vkSessionUsable() bool {
	if env := strings.TrimSpace(os.Getenv("VK_COOKIES")); env != "" {
		data, err := parseVKSessionInput(env)
		return err == nil && hasAuthorizedVKCookie(data.Cookies)
	}
	data, err := readVKSessionFile(vkSessionPath())
	return err == nil && hasAuthorizedVKCookie(data.Cookies)
}

// vkCookiesFileArg returns the saved session path only when it contains a real
// remixsid cookie. Unknown or empty files are left for the core to reject.
func vkCookiesFileArg() string {
	path := vkSessionPath()
	data, err := readVKSessionFile(path)
	if err != nil || !hasAuthorizedVKCookie(data.Cookies) {
		return ""
	}
	return path
}
