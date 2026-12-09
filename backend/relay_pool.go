package backend

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// relayPoolEndpoint — публичный endpoint пула ссылок VK / VK WorkSpace (ft-fins).
// Пул отдаётся только для известного Client ID.
const relayPoolEndpoint = "https://fturnconnect.mooo.com/api/relay/pool"

const relayPoolTimeout = 3 * time.Second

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
	return parseRelayPool(body)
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
//   - явный VK (с резервом) и direct/VLESS не меняются.
func applyRelayPoolToProfile(p *ProfileData, pool *relayPool) bool {
	if pool == nil || !isRelayProfile(p) {
		return false
	}
	cid := strings.TrimSpace(p.Cid)
	if cid == "" {
		return false
	}
	changed := false
	provider := strings.ToLower(strings.TrimSpace(p.Provider))
	legacyVkPin := provider != freeTurnProviderWorkspace && strings.TrimSpace(p.OtherRelayLink) == ""
	if legacyVkPin {
		if ws := pool.pick(pool.Workspace, cid); ws != "" {
			if vk := strings.TrimSpace(p.Links); vk != "" {
				p.OtherRelayLink = vk
				changed = true
			}
			if strings.TrimSpace(p.Links) != ws {
				p.Links = ws
				changed = true
			}
			if provider != freeTurnProviderWorkspace {
				p.Provider = freeTurnProviderWorkspace
				changed = true
			}
		}
	}
	if strings.ToLower(strings.TrimSpace(p.Provider)) == freeTurnProviderWorkspace &&
		strings.TrimSpace(p.OtherRelayLink) == "" {
		if vk := pool.pick(pool.VK, cid); vk != "" {
			p.OtherRelayLink = vk
			changed = true
		}
	}
	return changed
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
