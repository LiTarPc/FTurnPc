package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type App struct {
	ctx         context.Context
	orch        *Orchestrator
	trayEnabled atomic.Bool
	quitting    atomic.Bool
	trayIcon    []byte
	geoIPRuSRS  []byte
}

func NewApp(trayIcon, geoIPRuSRS []byte) *App {
	return &App{trayIcon: trayIcon, geoIPRuSRS: geoIPRuSRS}
}

func (a *App) Startup(ctx context.Context) {
	a.ctx = ctx

	// Keep the RU GeoIP rule-set independent from Wails' build output layout.
	// The source asset is embedded into the executable by each platform entrypoint
	// and materialized to configDir because sing-box local rule_sets require a path.
	if len(a.geoIPRuSRS) > 0 {
		if path, err := installEmbeddedGeoIPRuSRS(a.geoIPRuSRS); err != nil {
			log.Printf("[SB] WARN: failed to install embedded geoip-ru.srs: %v", err)
		} else {
			log.Printf("[SB] RU GeoIP rule-set ready: %s", path)
		}
	}

	a.orch = NewOrchestrator(ctx, a.updateTray)

	CleanupNetworkLeftovers()

	startTray(a.trayIcon,
		func() { runtime.WindowShow(ctx) },
		func() {
			if a.orch.IsRunning() {
				a.orch.Stop()
			} else {
				runtime.WindowShow(ctx)
			}
		},
		func() { a.quitting.Store(true); a.orch.Stop(); os.Exit(0) },
	)
}

func (a *App) updateTray(connected bool, rx, tx int64, workers int32) {
	setTrayStatus(connected, rx, tx, workers)
}

func (a *App) OnBeforeClose(ctx context.Context) bool {
	if a.trayEnabled.Load() && !a.quitting.Load() {
		runtime.WindowHide(ctx)
		return true
	}
	if a.orch.IsRunning() {
		a.orch.Stop()
	}
	return false
}

func (a *App) Connect(p ConnectParams) error { return a.orch.Start(p) }
func (a *App) Disconnect()                   { a.orch.Stop() }
func (a *App) IsRunning() bool               { return a.orch.IsRunning() }
func (a *App) NetworkReady() bool            { return IsInternetAvailable() }
func (a *App) CheckNAT() (*NATResult, error) { return CheckNATType() }

func (a *App) CheckVPN() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var found []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		n := strings.ToLower(iface.Name)
		if n == wgIface || n == singTunName || strings.HasPrefix(n, "fturn-") {
			continue
		}
		if strings.HasPrefix(n, "tun") || strings.HasPrefix(n, "tap") || strings.HasPrefix(n, "wg") ||
			strings.HasPrefix(n, "ppp") || strings.HasPrefix(n, "nordlynx") || strings.HasPrefix(n, "proton") ||
			strings.HasPrefix(n, "utun") || strings.HasPrefix(n, "ipsec") {
			found = append(found, iface.Name)
		}
	}
	return found
}

func (a *App) SaveProfile(name string, p ProfileData) error {
	if strings.ContainsAny(name, "\\/.") {
		return fmt.Errorf("invalid profile name")
	}
	p.Name = name
	// Новый ключ сразу получает ссылку из пула по Client ID (WorkSpace/VK).
	// Ошибка сети не мешает сохранению: останется ссылка из ключа.
	applyRelayPoolOnSave(&p)
	return saveProfileFile(name, &p)
}

func (a *App) GetProfile(name string) (*ProfileData, error) {
	if strings.ContainsAny(name, "\\/.") {
		return nil, fmt.Errorf("invalid profile name")
	}
	p, err := loadProfile(name)
	if err != nil {
		return nil, err
	}
	// Редактор должен сразу видеть ссылку WorkSpace из пула и вторую ссылку
	// для переключателя, а не только после сохранения или подключения.
	if enrichProfileFromPool(p) {
		if err := saveProfileFile(name, p); err != nil {
			emitSessionLog(a.ctx, "WARN", fmt.Sprintf("[FT] пул ссылок: не удалось сохранить профиль %s: %v", name, err))
		}
	}
	return p, nil
}

func (a *App) DeleteProfile(name string) error {
	if strings.ContainsAny(name, "\\/.") {
		return fmt.Errorf("invalid profile name")
	}
	return os.Remove(profilePath(name))
}

func (a *App) ListProfiles() map[string]ProfileData {
	dir := filepath.Join(configDir(), "profiles")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	result := make(map[string]ProfileData)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".json")
		var p ProfileData
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		if err := json.Unmarshal(data, &p); err != nil {
			continue
		}
		// Подтягиваем пул и здесь: список серверов должен сразу показывать
		// WorkSpace-источник по умолчанию, не дожидаясь открытия редактора.
		if enrichProfileFromPool(&p) {
			_ = saveProfileFile(name, &p)
		}
		result[name] = p
	}
	return result
}

func (a *App) CheckCoreUpdate() (CoreUpdateInfo, error) { return CheckCoreUpdate() }

func (a *App) UpdateCore(downloadURL string) error {
	wasRunning := a.orch != nil && a.orch.IsRunning()
	var lastParams ConnectParams
	if wasRunning {
		lastParams = a.orch.LastParams()
	}
	stopFn := func() {
		if wasRunning {
			a.orch.Stop()
		}
	}
	err := UpdateCore(a.ctx, downloadURL, stopFn)
	if err == nil && wasRunning {
		go func() {
			time.Sleep(1 * time.Second)
			if !a.orch.IsRunning() {
				_ = a.orch.Start(lastParams)
			}
		}()
	}
	return err
}

func (a *App) GetCoreVersion() string    { return GetCoreVersion() }
func (a *App) GetSingboxVersion() string { return singboxVersion() }

func (a *App) SelectAndReplaceCore() (string, error) {
	wasRunning := a.orch != nil && a.orch.IsRunning()
	var lastParams ConnectParams
	if wasRunning {
		lastParams = a.orch.LastParams()
	}
	stopFn := func() {
		if wasRunning {
			a.orch.Stop()
		}
	}
	newVer, err := SelectAndReplaceCore(a.ctx, stopFn)
	if err == nil && wasRunning {
		go func() {
			time.Sleep(1 * time.Second)
			if !a.orch.IsRunning() {
				_ = a.orch.Start(lastParams)
			}
		}()
	}
	return newVer, err
}
