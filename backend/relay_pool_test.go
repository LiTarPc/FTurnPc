package backend

import (
	"testing"
)

func TestParseRelayPool(t *testing.T) {
	body := []byte(`{"v":1,"workspace":[" https://calls.myteam.mail.ru/join/ws1 ",""],"vk":["https://vk.ru/call/join/vk1"]}`)
	pool := parseRelayPool(body)
	if pool == nil {
		t.Fatal("expected parsed pool")
	}
	if len(pool.Workspace) != 1 || pool.Workspace[0] != "https://calls.myteam.mail.ru/join/ws1" {
		t.Fatalf("workspace = %#v", pool.Workspace)
	}
	if len(pool.VK) != 1 || pool.VK[0] != "https://vk.ru/call/join/vk1" {
		t.Fatalf("vk = %#v", pool.VK)
	}

	if parseRelayPool([]byte(`{"v":2,"workspace":["x"]}`)) != nil {
		t.Fatal("version other than 1 must be rejected")
	}
	if parseRelayPool([]byte(`not json`)) != nil {
		t.Fatal("broken json must be rejected")
	}
}

func TestRelayPoolPickDeterministic(t *testing.T) {
	pool := &relayPool{
		Workspace: []string{"ws-a", "ws-b", "ws-c"},
		VK:        []string{"vk-a", "vk-b"},
	}
	const cid = "11da920d44e7dd0113aaf7b979685d11"
	first := pool.pick(pool.Workspace, cid)
	if first == "" {
		t.Fatal("expected workspace link")
	}
	for i := 0; i < 10; i++ {
		if got := pool.pick(pool.Workspace, cid); got != first {
			t.Fatalf("pick is not deterministic: %q != %q", got, first)
		}
	}
	if pool.pick(nil, cid) != "" {
		t.Fatal("empty list must pick nothing")
	}
	if pool.pick(pool.VK, cid) == "" {
		t.Fatal("expected vk link")
	}
}

func TestCallLinkDetection(t *testing.T) {
	if !isWorkspaceCallLink("https://calls.myteam.mail.ru/join/42lvmRH2Fe") {
		t.Fatal("workspace link not detected")
	}
	if isWorkspaceCallLink("https://vk.ru/call/join/abc") {
		t.Fatal("vk link misdetected as workspace")
	}
	if !isVkCallLink("https://vk.ru/call/join/9GLAhfKE5NrO8") {
		t.Fatal("vk link not detected")
	}
	if !isVkCallLink("https://m.vk.com/call/join/abc") {
		t.Fatal("subdomain vk link not detected")
	}
	if isVkCallLink("https://calls.myteam.mail.ru/join/abc") {
		t.Fatal("workspace link misdetected as vk")
	}
	if isVkCallLink("https://example.com/join") {
		t.Fatal("foreign host detected as vk")
	}
}

func TestApplyRelayPoolLegacyVKSwitchesToWorkspace(t *testing.T) {
	prof := &ProfileData{
		Name:     "old-key",
		Provider: freeTurnProviderVK,
		Cid:      "11da920d44e7dd0113aaf7b979685d11",
		Links:    "https://vk.ru/call/join/old",
	}
	pool := &relayPool{
		Workspace: []string{"https://calls.myteam.mail.ru/join/ws"},
		VK:        []string{"https://vk.ru/call/join/pool"},
	}
	if !applyRelayPoolToProfile(prof, pool) {
		t.Fatal("legacy vk pin must be updated")
	}
	if prof.Provider != freeTurnProviderWorkspace {
		t.Fatalf("provider = %q, want workspace", prof.Provider)
	}
	if prof.Links != "https://calls.myteam.mail.ru/join/ws" {
		t.Fatalf("links = %q", prof.Links)
	}
	if prof.OtherRelayLink != "https://vk.ru/call/join/old" {
		t.Fatalf("otherRelayLink = %q, want the old vk link", prof.OtherRelayLink)
	}
}

func TestApplyRelayPoolKeepsExplicitVKChoice(t *testing.T) {
	prof := &ProfileData{
		Provider:       freeTurnProviderVK,
		Cid:            "cid",
		Links:          "https://vk.ru/call/join/mine",
		OtherRelayLink: "https://calls.myteam.mail.ru/join/ws",
	}
	pool := &relayPool{Workspace: []string{"https://calls.myteam.mail.ru/join/pool"}}
	if applyRelayPoolToProfile(prof, pool) {
		t.Fatal("explicit VK choice must not be overridden")
	}
	if prof.Provider != freeTurnProviderVK || prof.Links != "https://vk.ru/call/join/mine" {
		t.Fatalf("profile changed: %+v", prof)
	}
}

func TestApplyRelayPoolFillsVKReserveForWorkspace(t *testing.T) {
	prof := &ProfileData{
		Provider: freeTurnProviderWorkspace,
		Cid:      "cid",
		Links:    "https://calls.myteam.mail.ru/join/ws",
	}
	pool := &relayPool{VK: []string{"https://vk.ru/call/join/pool"}}
	if !applyRelayPoolToProfile(prof, pool) {
		t.Fatal("workspace profile without reserve must get vk link")
	}
	if prof.OtherRelayLink != "https://vk.ru/call/join/pool" {
		t.Fatalf("otherRelayLink = %q", prof.OtherRelayLink)
	}
	if prof.Provider != freeTurnProviderWorkspace || prof.Links != "https://calls.myteam.mail.ru/join/ws" {
		t.Fatalf("active side must not change: %+v", prof)
	}
}

func TestApplyRelayPoolSkipsDirectAndEmptyCID(t *testing.T) {
	pool := &relayPool{Workspace: []string{"https://calls.myteam.mail.ru/join/ws"}}
	direct := &ProfileData{Provider: freeTurnProviderDirect, Cid: "cid"}
	if applyRelayPoolToProfile(direct, pool) {
		t.Fatal("direct profile must be skipped")
	}
	noCid := &ProfileData{Provider: freeTurnProviderVK}
	if applyRelayPoolToProfile(noCid, pool) {
		t.Fatal("profile without cid must be skipped")
	}
}

func TestApplyRelayPoolFixesWorkspaceProviderWithVKLink(t *testing.T) {
	prof := &ProfileData{
		Provider: freeTurnProviderWorkspace,
		Cid:      "cid",
		Links:    "https://vk.ru/call/join/old",
	}
	pool := &relayPool{
		Workspace: []string{"https://calls.myteam.mail.ru/join/ws"},
		VK:        []string{"https://vk.ru/call/join/pool"},
	}
	if !applyRelayPoolToProfile(prof, pool) {
		t.Fatal("mismatched provider/link must be fixed")
	}
	if prof.Provider != freeTurnProviderWorkspace {
		t.Fatalf("provider = %q", prof.Provider)
	}
	if prof.Links != "https://calls.myteam.mail.ru/join/ws" {
		t.Fatalf("links = %q, want workspace from pool", prof.Links)
	}
	if prof.OtherRelayLink != "https://vk.ru/call/join/old" {
		t.Fatalf("otherRelayLink = %q, want the old vk link", prof.OtherRelayLink)
	}
}

func TestApplyRelayPoolFillsEmptyProviderDefaultsToWorkspace(t *testing.T) {
	prof := &ProfileData{
		Cid:   "cid",
		Links: "https://vk.ru/call/join/old",
	}
	pool := &relayPool{
		Workspace: []string{"https://calls.myteam.mail.ru/join/ws"},
		VK:        []string{"https://vk.ru/call/join/pool"},
	}
	if !applyRelayPoolToProfile(prof, pool) {
		t.Fatal("empty provider with a legacy vk link must switch to workspace")
	}
	if prof.Provider != freeTurnProviderWorkspace || prof.Links != "https://calls.myteam.mail.ru/join/ws" {
		t.Fatalf("profile = %+v", prof)
	}
}

func TestApplyRelayPoolRestoresExplicitVKLink(t *testing.T) {
	prof := &ProfileData{
		Provider:       freeTurnProviderVK,
		Cid:            "cid",
		OtherRelayLink: "https://calls.myteam.mail.ru/join/ws",
	}
	pool := &relayPool{
		Workspace: []string{"https://calls.myteam.mail.ru/join/pool"},
		VK:        []string{"https://vk.ru/call/join/pool"},
	}
	if !applyRelayPoolToProfile(prof, pool) {
		t.Fatal("missing active vk link must be restored")
	}
	if prof.Provider != freeTurnProviderVK || prof.Links != "https://vk.ru/call/join/pool" {
		t.Fatalf("profile = %+v", prof)
	}
	if prof.OtherRelayLink != "https://calls.myteam.mail.ru/join/ws" {
		t.Fatalf("workspace reserve lost: %+v", prof)
	}
}

func TestApplyRelayPoolKeepsWorkspaceLinkWithEmptyProvider(t *testing.T) {
	prof := &ProfileData{
		Cid:   "cid",
		Links: "https://calls.myteam.mail.ru/join/ws",
	}
	pool := &relayPool{
		Workspace: []string{"https://calls.myteam.mail.ru/join/pool"},
		VK:        []string{"https://vk.ru/call/join/pool"},
	}
	if !applyRelayPoolToProfile(prof, pool) {
		t.Fatal("workspace link with empty provider must be normalized")
	}
	if prof.Provider != freeTurnProviderWorkspace {
		t.Fatalf("provider = %q", prof.Provider)
	}
	if prof.Links != "https://calls.myteam.mail.ru/join/ws" {
		t.Fatalf("active workspace link lost: %q", prof.Links)
	}
	if prof.OtherRelayLink != "https://vk.ru/call/join/pool" {
		t.Fatalf("otherRelayLink = %q, want vk reserve", prof.OtherRelayLink)
	}
}

func TestBuildRelayPoolPreview(t *testing.T) {
	const cid = "11da920d44e7dd0113aaf7b979685d11"
	pool := &relayPool{
		Workspace: []string{
			"https://calls.myteam.mail.ru/join/a",
			"https://calls.myteam.mail.ru/join/b",
		},
		VK: []string{"https://vk.ru/call/join/x"},
	}
	preview := buildRelayPoolPreview(pool, cid)
	if preview.Workspace != pool.pick(pool.Workspace, cid) {
		t.Fatalf("workspace = %q, want deterministic pick", preview.Workspace)
	}
	if preview.VK != "https://vk.ru/call/join/x" {
		t.Fatalf("vk = %q", preview.VK)
	}
	if empty := buildRelayPoolPreview(nil, cid); empty.Workspace != "" || empty.VK != "" {
		t.Fatalf("nil pool preview = %+v", empty)
	}
}
