package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Вход в обычный VK через браузер: приложение открывает Edge/Chrome с
// отдельным временным профилем, пользователь входит в аккаунт, а мы читаем
// cookie через DevTools Protocol и сохраняем их в тот же vk-session.json.
// Ручное копирование заголовка Cookie остаётся только резервным способом.

const vkBrowserLoginURL = "https://vk.ru/"

const vkBrowserDefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) " +
	"AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0"

var errVKBrowserNotFound = errors.New("не найден Microsoft Edge или Google Chrome")

type vkBrowserLoginState struct {
	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
}

var vkBrowserLogin vkBrowserLoginState

// StartVKBrowserLogin запускает вход в VK в отдельном окне браузера.
// Повторный вызов во время уже открытого окна ничего не делает.
func (a *App) StartVKBrowserLogin() error {
	vkBrowserLogin.mu.Lock()
	if vkBrowserLogin.running {
		vkBrowserLogin.mu.Unlock()
		return nil
	}
	exe, err := findBrowserExecutable()
	if err != nil {
		vkBrowserLogin.mu.Unlock()
		return err
	}
	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	vkBrowserLogin.running = true
	vkBrowserLogin.cancel = cancel
	vkBrowserLogin.mu.Unlock()

	go runVKBrowserLogin(ctx, exe)
	return nil
}

// CancelVKBrowserLogin закрывает окно входа, если оно открыто.
func (a *App) CancelVKBrowserLogin() {
	vkBrowserLogin.mu.Lock()
	cancel := vkBrowserLogin.cancel
	vkBrowserLogin.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func runVKBrowserLogin(ctx context.Context, exe string) {
	defer func() {
		vkBrowserLogin.mu.Lock()
		vkBrowserLogin.running = false
		vkBrowserLogin.cancel = nil
		vkBrowserLogin.mu.Unlock()
	}()

	emitVKLoginEvent(ctx, "starting", "Открываем браузер для входа в VK…")

	port, err := freeTCPPort()
	if err != nil {
		emitVKLoginEvent(ctx, "error", "Не удалось открыть локальный порт: "+err.Error())
		return
	}
	profileDir, err := os.MkdirTemp("", "fturn-vk-login-")
	if err != nil {
		emitVKLoginEvent(ctx, "error", "Не удалось создать временный профиль браузера: "+err.Error())
		return
	}
	defer func() { _ = os.RemoveAll(profileDir) }()

	cmd := exec.Command(exe,
		fmt.Sprintf("--remote-debugging-port=%d", port),
		"--remote-debugging-address=127.0.0.1",
		"--remote-allow-origins=*",
		"--user-data-dir="+profileDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-session-crashed-bubble",
		"--disable-features=Translate,MediaRouter",
		// Приложение часто запущено от администратора. Без этого флага
		// Chromium может перезапуститься без прав и завершить исходный
		// процесс, из-за чего подключение к DevTools срывается.
		"--do-not-de-elevate",
		vkBrowserLoginURL,
	)
	cmd.Dir = profileDir
	if err := cmd.Start(); err != nil {
		emitVKLoginEvent(ctx, "error", "Не удалось запустить браузер: "+err.Error())
		return
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}()

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	// Ждём именно отладочный порт, а не завершение процесса: Edge/Chrome
	// могут передать управление дочернему процессу и выйти.
	if err := waitForDevToolsEndpoint(ctx, baseURL, waitCh); err != nil {
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			emitVKLoginEvent(ctx, "canceled", "Вход в VK отменён")
			return
		}
		emitVKLoginEvent(ctx, "error", err.Error())
		return
	}

	var (
		client      *cdpClient
		ws          *websocket.Conn
		wsCloseOnce sync.Once
	)
	closeConn := func() {
		wsCloseOnce.Do(func() {
			if ws != nil {
				_ = ws.Close()
			}
		})
		ws = nil
		client = nil
	}
	// Закрываем только свой временный браузер — через DevTools, потому что
	// исходный процесс мог уже завершиться после передачи управления.
	closeBrowser := func() {
		if client != nil {
			closeCtx, cancelClose := context.WithTimeout(context.Background(), 3*time.Second)
			_ = client.call(closeCtx, "Browser.close", nil, nil)
			cancelClose()
		}
		closeConn()
	}
	defer closeBrowser()

	connect := func() error {
		closeConn()
		target, err := findVKPageTarget(ctx, baseURL)
		if err != nil {
			return err
		}
		dialer := websocket.Dialer{HandshakeTimeout: 7 * time.Second}
		conn, _, err := dialer.DialContext(ctx, target.WebSocketDebuggerURL, nil)
		if err != nil {
			return err
		}
		ws = conn
		client = &cdpClient{ws: conn}
		go func(c *websocket.Conn) {
			<-ctx.Done()
			_ = c.Close()
		}(conn)
		return client.call(ctx, "Network.enable", nil, nil)
	}

	if err := connect(); err != nil {
		if ctx.Err() != nil {
			emitVKLoginEvent(ctx, "canceled", "Вход в VK отменён")
			return
		}
		emitVKLoginEvent(ctx, "error", "Не удалось подключиться к браузеру: "+err.Error())
		return
	}

	userAgent := vkBrowserFetchUserAgent(ctx, client)

	deadline := time.Now().Add(10 * time.Minute)
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()
	lastConnect := time.Now()
	for {
		select {
		case <-ctx.Done():
			emitVKLoginEvent(ctx, "canceled", "Вход в VK отменён")
			return
		case <-waitCh:
			// Исходный процесс завершился, но браузер может жить дальше.
			// Дальше ориентируемся на отладочный порт.
			waitCh = nil
		case <-ticker.C:
		}

		if time.Now().After(deadline) {
			emitVKLoginEvent(ctx, "error", "Время ожидания входа в VK истекло")
			return
		}

		cookies, err := getAllVKCookies(ctx, client)
		if err != nil {
			if ctx.Err() != nil {
				continue
			}
			if !devToolsAlive(baseURL) {
				emitVKLoginEvent(ctx, "canceled", "Окно браузера закрыто, вход в VK не завершён")
				return
			}
			// Вкладка могла пересоздаться при навигации — переподключаемся.
			if time.Since(lastConnect) > 3*time.Second {
				lastConnect = time.Now()
				if rerr := connect(); rerr != nil {
					continue
				}
				userAgent = vkBrowserFetchUserAgent(ctx, client)
			}
			continue
		}
		header := buildVKCookieHeader(cookies)
		if !hasAuthorizedVKCookie(header) {
			continue
		}
		if userAgent == "" {
			userAgent = vkBrowserDefaultUserAgent
		}
		if err := saveVKSession(header, userAgent); err != nil {
			emitVKLoginEvent(ctx, "error", "Не удалось сохранить VK-сессию: "+err.Error())
			return
		}
		emitVKLoginEvent(ctx, "saved", "Вход выполнен, VK-сессия сохранена")
		time.Sleep(800 * time.Millisecond)
		return
	}
}

type cdpTarget struct {
	Type                 string `json:"type"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

func waitForDevToolsEndpoint(ctx context.Context, baseURL string, waitCh <-chan error) error {
	httpClient := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(40 * time.Second)
	var exitedAt time.Time
	for {
		select {
		case <-ctx.Done():
			return context.Canceled
		case <-waitCh:
			// Запоминаем завершение исходного процесса, но не считаем его
			// фатальным: браузер мог перезапуститься отдельным процессом.
			if exitedAt.IsZero() {
				exitedAt = time.Now()
			}
			waitCh = nil
		default:
		}
		if !exitedAt.IsZero() && time.Since(exitedAt) > 12*time.Second {
			return errors.New("браузер не открыл отладочный порт. Закройте все окна Edge/Chrome и попробуйте снова")
		}
		if time.Now().After(deadline) {
			return errors.New("браузер не открыл отладочный порт за 40 секунд")
		}

		resp, err := httpClient.Get(baseURL + "/json/version")
		if err == nil {
			ok := resp.StatusCode == http.StatusOK
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
			_ = resp.Body.Close()
			if ok {
				return nil
			}
		}

		select {
		case <-ctx.Done():
			return context.Canceled
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func findVKPageTarget(ctx context.Context, baseURL string) (cdpTarget, error) {
	httpClient := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(25 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return cdpTarget{}, context.Canceled
		default:
		}

		resp, err := httpClient.Get(baseURL + "/json/list")
		if err != nil {
			lastErr = err
			time.Sleep(400 * time.Millisecond)
			continue
		}
		var targets []cdpTarget
		err = json.NewDecoder(resp.Body).Decode(&targets)
		_ = resp.Body.Close()
		if err != nil {
			lastErr = err
			time.Sleep(400 * time.Millisecond)
			continue
		}
		chosen := cdpTarget{}
		for _, t := range targets {
			if t.WebSocketDebuggerURL == "" {
				continue
			}
			if t.Type == "page" && strings.Contains(strings.ToLower(t.URL), "vk") {
				chosen = t
				break
			}
			if chosen.WebSocketDebuggerURL == "" && t.Type == "page" {
				chosen = t
			}
		}
		if chosen.WebSocketDebuggerURL != "" {
			return chosen, nil
		}
		lastErr = errors.New("браузер ещё не открыл вкладку")
		time.Sleep(400 * time.Millisecond)
	}
	if lastErr == nil {
		lastErr = errors.New("браузер не ответил")
	}
	return cdpTarget{}, fmt.Errorf("не удалось подключиться к браузеру: %w", lastErr)
}

func devToolsAlive(baseURL string) bool {
	httpClient := &http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := httpClient.Get(baseURL + "/json/version")
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func getAllVKCookies(ctx context.Context, client *cdpClient) ([]cdpCookie, error) {
	var cookies struct {
		Cookies []cdpCookie `json:"cookies"`
	}
	if err := client.call(ctx, "Network.getAllCookies", nil, &cookies); err == nil {
		return cookies.Cookies, nil
	} else if ctx.Err() != nil {
		return nil, err
	}
	// Запасной вариант для сборок, где getAllCookies недоступен на вкладке.
	var storage struct {
		Cookies []cdpCookie `json:"cookies"`
	}
	if err := client.call(ctx, "Storage.getCookies", nil, &storage); err != nil {
		return nil, err
	}
	return storage.Cookies, nil
}

type cdpClient struct {
	ws *websocket.Conn
	id int64
	mu sync.Mutex
}

func (c *cdpClient) call(ctx context.Context, method string, params any, out any) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	id := c.id
	c.id++
	payload := map[string]any{"id": id, "method": method}
	if params != nil {
		payload["params"] = params
	}
	if err := c.ws.WriteJSON(payload); err != nil {
		return err
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		_ = c.ws.SetReadDeadline(time.Now().Add(15 * time.Second))
		var raw json.RawMessage
		if err := c.ws.ReadJSON(&raw); err != nil {
			return err
		}
		var msg struct {
			ID     int64           `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}
		if msg.ID != id {
			continue
		}
		if msg.Error != nil {
			return fmt.Errorf("%s: %s", method, msg.Error.Message)
		}
		if out != nil && len(msg.Result) > 0 {
			if err := json.Unmarshal(msg.Result, out); err != nil {
				return err
			}
		}
		return nil
	}
}

func vkBrowserFetchUserAgent(ctx context.Context, client *cdpClient) string {
	var eval struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	err := client.call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    "navigator.userAgent",
		"returnByValue": true,
	}, &eval)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(eval.Result.Value)
}

type cdpCookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Expires  float64 `json:"expires"`
	HTTPOnly bool    `json:"httpOnly"`
	Secure   bool    `json:"secure"`
}

// Порядок как в Android-клиенте: более специфичные хосты важнее, поэтому
// cookie с login.vk.ru побеждают одноимённые cookie с .vk.ru.
var vkCookieHostPriority = []string{
	"id.vk.com",
	"vk.com",
	"login.vk.com",
	"id.vk.ru",
	"m.vk.ru",
	"vk.ru",
	"login.vk.ru",
}

func vkCookieRank(domain string) (int, bool) {
	d := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), ".")
	rank := -1
	for i, host := range vkCookieHostPriority {
		if d == host {
			rank = i
		}
	}
	return rank, rank >= 0
}

type vkCookieChoice struct {
	rank  int
	name  string
	value string
	order int
}

// buildVKCookieHeader собирает заголовок Cookie для ядра из cookie браузера.
func buildVKCookieHeader(cookies []cdpCookie) string {
	now := float64(time.Now().Unix())
	chosen := make(map[string]vkCookieChoice)
	for i, c := range cookies {
		name := strings.TrimSpace(c.Name)
		if name == "" || strings.EqualFold(c.Value, "DELETED") {
			continue
		}
		if c.Expires > 0 && c.Expires < now {
			continue
		}
		rank, ok := vkCookieRank(c.Domain)
		if !ok {
			continue
		}
		key := strings.ToLower(name)
		prev, exists := chosen[key]
		if !exists || rank >= prev.rank {
			chosen[key] = vkCookieChoice{rank: rank, name: name, value: c.Value, order: i}
		}
	}
	list := make([]vkCookieChoice, 0, len(chosen))
	for _, c := range chosen {
		list = append(list, c)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].order < list[j].order })
	parts := make([]string, 0, len(list))
	for _, c := range list {
		parts = append(parts, c.name+"="+c.value)
	}
	return strings.Join(parts, "; ")
}

func emitVKLoginEvent(ctx context.Context, state, message string) {
	if ctx == nil {
		return
	}
	runtime.EventsEmit(ctx, "vk_login_status", map[string]string{
		"state":   state,
		"message": message,
	})
}

func freeTCPPort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = l.Close() }()
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("не удалось определить свободный порт")
	}
	return addr.Port, nil
}

func findBrowserExecutable() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("FTURN_BROWSER")); custom != "" {
		if info, err := os.Stat(custom); err == nil && !info.IsDir() {
			return custom, nil
		}
	}
	var candidates []string
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		if dir := strings.TrimSpace(os.Getenv(env)); dir != "" {
			candidates = append(candidates,
				filepath.Join(dir, "Microsoft", "Edge", "Application", "msedge.exe"),
				filepath.Join(dir, "Google", "Chrome", "Application", "chrome.exe"),
			)
		}
	}
	if dir := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); dir != "" {
		candidates = append(candidates,
			filepath.Join(dir, "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(dir, "Google", "Chrome", "Application", "chrome.exe"),
		)
	}
	for _, path := range candidates {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
	}
	return "", errVKBrowserNotFound
}
