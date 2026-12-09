package backend

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// relayPoolEndpoint — публичный endpoint пула ссылок VK / VK WorkSpace (ft-fins).
// Пул отдаётся только для известного Client ID.
const relayPoolEndpoint = "https://fturnconnect.mooo.com/api/relay/pool"

const relayPoolTimeout = 3 * time.Second

// Несколько вызовов подряд (редактор профиля, сохранение, запуск) не должны
// каждый раз ходить в сеть: кэш на минуту сглаживает это и ускоряет UI.
const relayPoolCacheTTL = time.Minute

var (
	relayPoolCacheMu sync.Mutex
	relayPoolCache   = map[string]relayPoolCacheEntry{}
)

type relayPoolCacheEntry struct {
	pool *relayPool
	at   time.Time
}

// relayPool — ответ endpoint'а: {"v":1,"workspace":[...],"vk":[...]}.
type relayPool struct {
	V         int      `json:"v"`
	Workspace []string `json:"workspace"`
	VK        []string `json:"vk"`
}

func parseRelayPool(body []byte) *relayPool {
	var p relayPool
	if err := json.Unmarshal(body, &p); err != nil {
		return nil
	}
	if p.V != 1 {
		return nil
	}
	p.Workspace = cleanRelayLinks(p.Workspace)
	p.VK = cleanRelayLinks(p.VK)
	return &p
}

func cleanRelayLinks(links []string) []string {
	out := make([]string, 0, len(links))
	for _, link := range links {
		if v := strings.TrimSpace(link); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// fetchRelayPool получает пул по Client ID. Любая ошибка — nil: сеть не должна
// мешать подключению, в этом случае используется сохранённая ссылка.
func fetchRelayPool(cid string) *relayPool {
	cid = strings.TrimSpace(cid)
	if cid == "" {
		return nil
	}
	if pool := cachedRelayPool(cid); pool != nil {
		return pool
	}
	client := &http.Client{Timeout: relayPoolTimeout}
	resp, err := client.Get(relayPoolEndpoint + "?cid=" + url.QueryEscape(cid))
	if err != nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil
	}
	pool := parseRelayPool(body)
	if pool != nil {
		relayPoolCacheMu.Lock()
		relayPoolCache[cid] = relayPoolCacheEntry{pool: pool, at: time.Now()}
		relayPoolCacheMu.Unlock()
	}
	return pool
}

func cachedRelayPool(cid string) *relayPool {
	relayPoolCacheMu.Lock()
	defer relayPoolCacheMu.Unlock()
	entry, ok := relayPoolCache[cid]
	if !ok || time.Since(entry.at) > relayPoolCacheTTL {
		if ok {
			delete(relayPoolCache, cid)
		}
		return nil
	}
	return entry.pool
}

// pick — детерминированный выбор ссылки по Client ID (hash mod len, как в
// Android-клиенте): один и тот же клиент стабильно получает одну и ту же ссылку.
func (p *relayPool) pick(links []string, cid string) string {
	if p == nil || len(links) == 0 {
		return ""
	}
	h := int64(javaStringHash(cid))
	if h < 0 {
		h = -h
	}
	return links[h%int64(len(links))]
}

// javaStringHash повторяет String.hashCode() из Java/Kotlin (Client ID — ASCII).
func javaStringHash(s string) int32 {
	var h int32
	for _, r := range s {
		h = 31*h + int32(r)
	}
	return h
}

// isWorkspaceCallLink — гостевая ссылка звонка VK WorkSpace (VK Teams).
func isWorkspaceCallLink(link string) bool {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	return strings.EqualFold(u.Hostname(), "calls.myteam.mail.ru")
}

// isVkCallLink — обычная ссылка звонка VK.
func isVkCallLink(link string) bool {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	okHost := false
	for _, h := range []string{"vk.com", "vk.ru", "vk.me"} {
		if host == h || strings.HasSuffix(host, "."+h) {
			okHost = true
			break
		}
	}
	return okHost && strings.Contains(u.Path, "join")
}

func profileHasSingBox(p *ProfileData) bool {
	sb := strings.TrimSpace(string(p.SB))
	return sb != "" && sb != "null"
}

// isRelayProfile — профиль ходит через relay-ссылку (VK / WorkSpace): не direct
// и не sing-box/VLESS (у VLESS прямая связь без relay).
func isRelayProfile(p *ProfileData) bool {
	if p == nil || profileHasSingBox(p) {
		return false
	}
	return strings.ToLower(strings.TrimSpace(p.Provider)) != freeTurnProviderDirect
}

// applyRelayPoolToProfile дополняет профиль ссылками из пула, не перебивая
// явный выбор пользователя (та же семантика, что в Android-клиенте):
//   - старый ключ (VK без резервной ссылки) переключается на WorkSpace,
//     VK-ссылка уходит в резерв;
//   - WorkSpace без резерва получает VK-ссылку для переключателя;
//   - явный VK (VK-ссылка + резерв) и direct/VLESS не меняются.
//
// Дополнительно чинится смешанное состояние (provider=workspace, links=VK):
// активная ссылка обязана соответствовать источнику, иначе ядро получает
// WorkSpace-провайдер с VK-ссылкой и подключение падает.
func applyRelayPoolToProfile(p *ProfileData, pool *relayPool) bool {
	if pool == nil || !isRelayProfile(p) {
		return false
	}
	cid := strings.TrimSpace(p.Cid)
	if cid == "" {
		return false
	}

	provider := strings.ToLower(strings.TrimSpace(p.Provider))
	links := strings.TrimSpace(p.Links)
	other := strings.TrimSpace(p.OtherRelayLink)
	changed := false

	setLinks := func(v string) {
		if links != v {
			links = v
			changed = true
		}
	}
	setOther := func(v string) {
		if other != v {
			other = v
			changed = true
		}
	}

	// Явный выбор обычного VK: VK-ссылка активна и сохранён WorkSpace-резерв.
	// Пул не перебивает такой профиль.
	explicitVK := provider != freeTurnProviderWorkspace && links != "" &&
		isVkCallLink(links) && other != "" && isWorkspaceCallLink(other)
	if explicitVK {
		return false
	}

	// Активная ссылка другого типа, чем источник. Переносим её в резерв, чтобы
	// не потерять, и оставляем активную пустой до подстановки из пула.
	if provider == freeTurnProviderWorkspace && isVkCallLink(links) {
		previousOther := other
		setOther(links)
		if isWorkspaceCallLink(previousOther) {
			setLinks(previousOther)
		} else {
			setLinks("")
		}
	}
	if provider != freeTurnProviderWorkspace && isWorkspaceCallLink(links) {
		// Ссылка WorkSpace уже активна — это WorkSpace-профиль.
		provider = freeTurnProviderWorkspace
		changed = true
	}

	// Старый ключ: обычный VK без резерва — это не явный выбор, а наследие
	// до появления WorkSpace. Переводим на WorkSpace по умолчанию.
	legacyVkPin := provider != freeTurnProviderWorkspace && other == ""
	if legacyVkPin {
		if ws := pool.pick(pool.Workspace, cid); ws != "" {
			if links != "" && links != ws {
				setOther(links)
			}
			setLinks(ws)
			provider = freeTurnProviderWorkspace
			changed = true
		}
	}

	// Явный VK без активной ссылки: восстанавливаем VK из резерва или пула.
	if provider != freeTurnProviderWorkspace && links == "" {
		if isVkCallLink(other) {
			setLinks(other)
			setOther("")
		} else if vk := pool.pick(pool.VK, cid); vk != "" {
			setLinks(vk)
		}
	}

	if provider == freeTurnProviderWorkspace {
		if links == "" {
			if ws := pool.pick(pool.Workspace, cid); ws != "" {
				setLinks(ws)
			}
		}
		if other == "" {
			if vk := pool.pick(pool.VK, cid); vk != "" {
				setOther(vk)
			}
		}
	}

	if p.Links != links {
		p.Links = links
		changed = true
	}
	if p.OtherRelayLink != other {
		p.OtherRelayLink = other
		changed = true
	}
	if provider != "" && p.Provider != provider {
		p.Provider = provider
		changed = true
	}
	return changed
}

// RelayPoolPreview — ссылки, которые пул выдаст этому Client ID. Нужен для
// предпросмотра при добавлении ключа, до сохранения профиля.
type RelayPoolPreview struct {
	Workspace string `json:"workspace"`
	VK        string `json:"vk"`
}

func buildRelayPoolPreview(pool *relayPool, cid string) RelayPoolPreview {
	if pool == nil {
		return RelayPoolPreview{}
	}
	return RelayPoolPreview{
		Workspace: pool.pick(pool.Workspace, cid),
		VK:        pool.pick(pool.VK, cid),
	}
}

// PreviewRelayLinks возвращает пул для Client ID без сохранения профиля.
// Пустая структура означает, что пул недоступен или Client ID неизвестен.
func (a *App) PreviewRelayLinks(cid string) RelayPoolPreview {
	cid = strings.TrimSpace(cid)
	if cid == "" {
		return RelayPoolPreview{}
	}
	pool := fetchRelayPool(cid)
	if pool == nil {
		return RelayPoolPreview{}
	}
	return buildRelayPoolPreview(pool, cid)
}

// enrichProfileFromPool подтягивает пул при чтении профиля, чтобы редактор и
// список сразу видели обе ссылки и источник по умолчанию. Ошибка сети не
// мешает: профиль остаётся в сохранённом виде.
func enrichProfileFromPool(p *ProfileData) bool {
	if !isRelayProfile(p) {
		return false
	}
	pool := fetchRelayPool(p.Cid)
	if pool == nil {
		return false
	}
	return applyRelayPoolToProfile(p, pool)
}

// applyRelayPoolOnSave подтягивает пул при сохранении профиля (добавление ключа
// или правка). Ошибка сети не мешает сохранению.
func applyRelayPoolOnSave(p *ProfileData) {
	if !isRelayProfile(p) {
		return
	}
	if pool := fetchRelayPool(p.Cid); pool != nil {
		applyRelayPoolToProfile(p, pool)
	}
}
