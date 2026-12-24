package supervisor

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"

	"github.com/alnah/skixx/internal/browser"
)

const (
	headerCWD            = "X-Skixx-CWD"
	headerLocalStateDir  = "X-Skixx-Local-State-Dir"
	headerGlobalStateDir = "X-Skixx-Global-State-Dir"
)

type requestMetadata struct {
	CWD            string
	LocalStateDir  string
	GlobalStateDir string
}

type browserServiceKey struct {
	Local  string
	Global string
	Engine browser.Engine
}

func requestMetadataFrom(request *http.Request) requestMetadata {
	return requestMetadata{
		CWD:            request.Header.Get(headerCWD),
		LocalStateDir:  request.Header.Get(headerLocalStateDir),
		GlobalStateDir: request.Header.Get(headerGlobalStateDir),
	}
}

func absoluteHeaderPath(name string, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("%w: %s is required", errInvalidParams, name)
	}
	if strings.IndexByte(value, 0) >= 0 || strings.ContainsAny(value, "\r\n") {
		return "", fmt.Errorf("%w: %s is invalid", errInvalidParams, name)
	}
	if !filepath.IsAbs(value) {
		return "", fmt.Errorf("%w: %s must be absolute", errInvalidParams, name)
	}
	return filepath.Clean(value), nil
}

func resolveStateDirs(metadata requestMetadata) (browser.StateDirs, error) {
	if _, err := absoluteHeaderPath(headerCWD, metadata.CWD); err != nil {
		return browser.StateDirs{}, err
	}
	local, err := absoluteHeaderPath(headerLocalStateDir, metadata.LocalStateDir)
	if err != nil {
		return browser.StateDirs{}, err
	}
	global, err := absoluteHeaderPath(headerGlobalStateDir, metadata.GlobalStateDir)
	if err != nil {
		return browser.StateDirs{}, err
	}
	return browser.StateDirs{Local: local, Global: global}, nil
}

func resolveClientPath(cwd string, path string) (string, error) {
	cwd, err := absoluteHeaderPath(headerCWD, cwd)
	if err != nil {
		return "", err
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("%w: path is required", errInvalidParams)
	}
	if strings.IndexByte(path, 0) >= 0 || strings.ContainsAny(path, "\r\n") {
		return "", fmt.Errorf("%w: path is invalid", errInvalidParams)
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path), nil
	}
	return filepath.Join(cwd, path), nil
}

func (server *Server) useBrowserProfile(
	metadata requestMetadata,
	profile string,
	autoReap bool,
	engine browser.Engine,
	run func(*browser.PersistentService) error,
) error {
	return server.useBrowserWithReap(metadata, profile, autoReap, engine, run)
}

func (server *Server) useBrowserWithReap(
	metadata requestMetadata,
	profile string,
	autoReap bool,
	engine browser.Engine,
	run func(*browser.PersistentService) error,
) error {
	dirs, err := resolveStateDirs(metadata)
	if err != nil {
		return err
	}
	engine, err = server.resolveBrowserEngine(string(engine))
	if err != nil {
		return err
	}
	key := browserServiceKey{Local: dirs.Local, Global: dirs.Global, Engine: engine}

	server.browserMu.Lock()
	defer server.browserMu.Unlock()
	if server.closed.Load() {
		return errors.New("daemon closing")
	}
	if server.browserIsolation == browser.IsolationContainer {
		manager := server.managers[key]
		if manager == nil {
			manager = server.newProfileManager(server.managerOptions(dirs))
			if manager == nil {
				return errors.New("browser manager unavailable")
			}
			server.managers[key] = manager
		}
		service := manager.ServiceForProfile(profile, engine)
		if service == nil {
			return errors.New("browser profile service unavailable")
		}
		if autoReap {
			server.reapManagerOnFirstUse(key, manager)
		}
		return run(service)
	}

	service := server.browsers[key]
	if service == nil {
		service = server.newBrowserService(browser.PersistentServiceOptions{
			Engine:       engine,
			StateDirs:    dirs,
			BrowserBin:   server.browserBinFor(engine),
			Lifecycle:    server.lifecycle,
			Policy:       server.policy,
			Clock:        server.clock,
			ProcessGuard: server.processGuard,
			Logger:       server.logger.With("component", "browser"),
		})
		if service == nil {
			return errors.New("browser service unavailable")
		}
		server.browsers[key] = service
	}
	if autoReap {
		server.reapOnFirstUse(key, service)
	}
	return run(service)
}

func (server *Server) reapManagerOnFirstUse(key browserServiceKey, manager *browser.ProfileManager) {
	now := server.clock()
	if last, ok := server.lastReap[key]; ok && now.Sub(last) < defaultFirstUseReapCooldown {
		return
	}
	server.lastReap[key] = now
	ctx, cancel := context.WithTimeout(context.Background(), defaultReapTimeout)
	defer cancel()
	report, err := manager.Reap(ctx, now)
	server.logReapReport("first_use", report, err)
}

func (server *Server) reapOnFirstUse(key browserServiceKey, service *browser.PersistentService) {
	now := server.clock()
	if last, ok := server.lastReap[key]; ok && now.Sub(last) < defaultFirstUseReapCooldown {
		return
	}
	server.lastReap[key] = now
	ctx, cancel := context.WithTimeout(context.Background(), defaultReapTimeout)
	defer cancel()
	report, err := service.ReapAll(ctx, browser.ReapOptions{})
	server.logReapReport("first_use", report, err)
}

func (server *Server) browserEngineOrDefault() browser.Engine {
	if engine := browser.Engine(strings.TrimSpace(server.browserEngine)); engine != "" {
		return engine
	}
	return browser.DefaultEngine
}

// browserBinFor returns the configured host browser binary only for the
// daemon's configured engine. Other engines resolve their own executable so a
// Moli path never reaches Chrome and a Chrome path never reaches Moli.
func (server *Server) browserBinFor(engine browser.Engine) string {
	if engine == server.browserEngineOrDefault() {
		return server.browserBin
	}
	return ""
}

func (server *Server) resolveBrowserEngine(raw string) (browser.Engine, error) {
	engine := browser.Engine(strings.TrimSpace(raw))
	if engine == "" {
		engine = server.browserEngineOrDefault()
	}
	if _, err := browser.NewEngineRegistry().Descriptor(engine); err != nil {
		return "", err
	}
	return engine, nil
}

func (server *Server) poolFor(engine browser.Engine) (*browser.Pool, error) {
	engine, err := server.resolveBrowserEngine(string(engine))
	if err != nil {
		return nil, err
	}
	pool := server.pools[engine]
	if pool == nil {
		return nil, fmt.Errorf("browser pool unavailable for engine %s", engine)
	}
	return pool, nil
}

func (server *Server) managerOptions(dirs browser.StateDirs) browser.ManagerOptions {
	return browser.ManagerOptions{
		StateDirs:           dirs,
		Isolation:           browser.IsolationContainer,
		Runtime:             server.runtime,
		Image:               server.browserImage,
		SeccompProfile:      server.browserSeccomp,
		ProxyEnv:            server.proxyEnv,
		ProcessGuard:        server.processGuard,
		BrowserBinForEngine: server.browserBinFor,
		ServiceOptions: browser.PersistentServiceOptions{
			Lifecycle:    server.lifecycle,
			Policy:       server.policy,
			Clock:        server.clock,
			ProcessGuard: server.processGuard,
			Logger:       server.logger.With("component", "browser"),
		},
		ServiceFactory: server.newBrowserService,
	}
}

func sortedBrowserServiceKeys(services map[browserServiceKey]*browser.PersistentService) []browserServiceKey {
	keys := make([]browserServiceKey, 0, len(services))
	for key := range services {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i int, j int) bool {
		if keys[i].Local != keys[j].Local {
			return keys[i].Local < keys[j].Local
		}
		if keys[i].Global != keys[j].Global {
			return keys[i].Global < keys[j].Global
		}
		return keys[i].Engine < keys[j].Engine
	})
	return keys
}
