package serve

import (
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stubbedev/opcov/internal/live"
	"github.com/stubbedev/opcov/internal/local"
	"github.com/stubbedev/opcov/internal/outcomes"
	"github.com/stubbedev/opcov/internal/routes"
)

const (
	quiet          = 50 * time.Millisecond
	idleChecks     = 4
	minIdleCheck   = time.Second
	maxIdleCheck   = time.Minute
	autoloadMaps   = "vendor/composer"
	configDir      = "config"
	updatedJoiner  = ", "
	logPrefix      = "opcov serve: "
	logIndexed     = "indexed %d file(s) in %s, listening on %s"
	logTested      = "indexed %d file(s) with the autoload-dev sources in %s"
	logAnalysed    = "analysed %d file(s) in %s"
	logUpdated     = "updated %s in %s"
	logRebuilt     = "rebuilt the index in %s: %s"
	logDropped     = "dropped the index of the autoload-dev sources: %s"
	logIdle        = "stopping after %s without a query"
	logTyped       = "typed the outcomes of %d file(s) in %s"
	logRouted      = "read the routes %s in %s"
	logDescribed   = "described a change in %s"
	errRunning     = "opcov serve is already running on %s"
	errStale       = "cannot remove the stale socket %s: %w"
	errListen      = "cannot listen on %s: %w"
	errAccept      = "cannot accept on %s: %w"
	errRemove      = "cannot remove %s: %w"
	errTestedGone  = "the index of the autoload-dev sources was dropped while answering"
	errUnknownKind = "invalid request: unknown message %d"
)

type Options struct {
	Root     string
	Version  string
	Identity []byte
	Idle     time.Duration
	Log      io.Writer
	Routes   *routes.Routes
}

type server struct {
	options  Options
	root     string
	socket   string
	listener net.Listener
	logMu    sync.Mutex
	mu       sync.RWMutex
	main     *live.Live
	tested   *live.Live
	watcher  *watcher
	listed   *routes.Routes
	pendMu   sync.Mutex
	pending  []string
	rescan   bool
	last     atomic.Int64
	stopping atomic.Bool
	handlers sync.WaitGroup
	warming  sync.WaitGroup
}

func elapsed(since time.Time) string {
	d := time.Since(since)
	switch {
	case d >= time.Second:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d >= time.Millisecond:
		return fmt.Sprintf("%.1fms", float64(d)/float64(time.Millisecond))
	case d >= time.Microsecond:
		return fmt.Sprintf("%.1fµs", float64(d)/float64(time.Microsecond))
	}
	return fmt.Sprintf("%dns", d.Nanoseconds())
}

func (s *server) store() live.Store {
	return live.Store{Identity: s.options.Identity, Notices: s.options.Log}
}

func (s *server) logf(format string, args ...any) {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	fmt.Fprintf(s.options.Log, logPrefix+format+"\n", args...)
}

func bind(socket string) (net.Listener, error) {
	if conn, err := net.Dial(unixNetwork, socket); err == nil {
		return nil, errors.Join(fmt.Errorf(errRunning, socket), conn.Close())
	}
	if err := os.Remove(socket); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf(errStale, socket, err)
	}
	if err := local.CreateParent(socket); err != nil {
		return nil, err
	}
	listener, err := net.Listen(unixNetwork, socket)
	if err != nil {
		return nil, fmt.Errorf(errListen, socket, err)
	}
	return listener, nil
}

func Serve(options Options) error {
	root, err := Canonical(options.Root)
	if err != nil {
		return err
	}
	socket, err := SocketPath(root)
	if err != nil {
		return err
	}
	listener, err := bind(socket)
	if err != nil {
		return err
	}
	s := &server{options: options, root: root, socket: socket, listener: listener, listed: options.Routes}
	started := time.Now()
	s.main, err = s.open(live.Autoloaded)
	if err != nil {
		return errors.Join(err, listener.Close())
	}
	s.logf(logIndexed, s.main.Scanned(), elapsed(started), socket)
	w, err := newWatcher()
	if err != nil {
		return errors.Join(err, s.close(listener))
	}
	s.watcher = w
	refreshed := make(chan struct{})
	go s.refresh(w, refreshed)
	if err := s.watch(); err != nil {
		return errors.Join(err, w.close(), s.close(listener))
	}
	s.warm()
	s.last.Store(time.Now().UnixNano())
	if options.Idle > 0 {
		go s.watchdog()
	}
	acceptErr := s.accept()
	s.handlers.Wait()
	watchErr := w.close()
	<-refreshed
	return errors.Join(acceptErr, watchErr, s.close(listener))
}

func (s *server) close(listener net.Listener) error {
	s.warming.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	errs := []error{s.main.Close()}
	if s.tested != nil {
		errs = append(errs, s.tested.Close())
	}
	if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

type watchTarget struct {
	path      string
	recursive bool
}

func (s *server) watch() error {
	targets := []watchTarget{{s.root, false}, {filepath.Join(s.root, autoloadMaps), false}, {filepath.Join(s.root, configDir), true}}
	for _, entry := range s.main.WatchedWithTests() {
		targets = append(targets, watchTarget{entry, true})
	}
	return s.watchAll(append(targets, s.foundTargets()...))
}

func (s *server) foundTargets() []watchTarget {
	var targets []watchTarget
	for _, directory := range s.main.ScriptDirectories() {
		targets = append(targets, watchTarget{directory, false})
	}
	for _, cache := range s.main.DiscoveryCaches() {
		targets = append(targets, watchTarget{filepath.Dir(cache), false})
	}
	for _, directory := range s.main.ViewDirectories() {
		targets = append(targets, watchTarget{directory, true})
	}
	return targets
}

func (s *server) watchAll(targets []watchTarget) error {
	for _, t := range targets {
		if _, err := os.Stat(t.path); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		if err := s.watcher.add(t.path, t.recursive); err != nil {
			return err
		}
	}
	return nil
}

func (s *server) refresh(w *watcher, done chan<- struct{}) {
	defer close(done)
	events := w.events()
	for {
		select {
		case err := <-w.errors():
			if !s.failed(err) {
				continue
			}
		case path, open := <-events:
			if !open {
				return
			}
			s.queue(path)
		}
		timer := time.NewTimer(quiet)
		for settled := false; !settled; {
			select {
			case path, open := <-events:
				if !open {
					timer.Stop()
					return
				}
				s.queue(path)
				timer.Reset(quiet)
			case err := <-w.errors():
				s.failed(err)
			case <-timer.C:
				settled = true
			}
		}
		if err := s.sync(nil); err != nil {
			s.logf("%v", err)
		}
	}
}

func (s *server) failed(err error) bool {
	if !overflowed(err) {
		s.logf("%v", err)
		return false
	}
	s.pendMu.Lock()
	s.rescan = true
	s.pendMu.Unlock()
	return true
}

func (s *server) queue(path string) {
	s.pendMu.Lock()
	s.pending = append(s.pending, path)
	s.pendMu.Unlock()
}

func (s *server) warm() {
	s.warming.Go(func() {
		started := time.Now()
		s.mu.RLock()
		analysed := s.main.Warm()
		if s.tested != nil {
			analysed += s.tested.Warm()
		}
		s.mu.RUnlock()
		s.logf(logAnalysed, analysed, elapsed(started))
	})
}

func (s *server) sync(extra []string) error {
	s.pendMu.Lock()
	paths := slices.Concat(s.pending, extra)
	s.pending = nil
	rescan := s.rescan
	s.rescan = false
	s.pendMu.Unlock()
	if rescan {
		return s.rescanAll()
	}
	paths = slices.DeleteFunc(paths, func(path string) bool { return !live.Relevant(s.root, path) })
	if len(paths) == 0 {
		return nil
	}
	started := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tested != nil {
		refreshed, err := s.tested.Refresh(paths)
		if err != nil {
			return err
		}
		if rebuild, ok := refreshed.(live.Rebuild); ok {
			if err := s.dropTestedLocked(rebuild.Reason); err != nil {
				return err
			}
		}
	}
	refreshed, err := s.main.Refresh(paths)
	if err != nil {
		return err
	}
	switch r := refreshed.(type) {
	case live.Updated:
		s.logf(logUpdated, strings.Join(r.Files, updatedJoiner), elapsed(started))
	case live.Rebuild:
		return s.rebuildLocked(started, r.Reason)
	}
	return nil
}

func (s *server) rescanAll() error {
	started := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.rescanLocked(started)
	if err != nil {
		s.pendMu.Lock()
		s.rescan = true
		s.pendMu.Unlock()
	}
	return err
}

func (s *server) rescanLocked(started time.Time) error {
	if s.tested != nil {
		if err := s.dropTestedLocked(errOverflow); err != nil {
			return err
		}
	}
	return s.rebuildLocked(started, errOverflow)
}

func (s *server) dropTestedLocked(reason string) error {
	err := s.tested.Close()
	s.tested = nil
	s.logf(logDropped, reason)
	return err
}

func (s *server) rebuildLocked(started time.Time, reason string) error {
	rebuilt, err := s.open(live.Autoloaded)
	if err != nil {
		return err
	}
	old := s.main
	s.main = rebuilt
	s.logf(logRebuilt, elapsed(started), reason)
	if err := errors.Join(old.Close(), s.watchAll(s.foundTargets())); err != nil {
		return err
	}
	s.warm()
	return nil
}

func (s *server) develop() error {
	s.mu.RLock()
	ready := s.tested != nil
	s.mu.RUnlock()
	if ready {
		return nil
	}
	started := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tested != nil {
		return nil
	}
	tested, err := s.open(live.WithTests)
	if err != nil {
		return err
	}
	s.tested = tested
	s.logf(logTested, tested.Scanned(), elapsed(started))
	s.warm()
	return nil
}

func (s *server) watchdog() {
	interval := min(max(s.options.Idle/idleChecks, minIdleCheck), maxIdleCheck)
	for {
		time.Sleep(interval)
		if s.stopping.Load() {
			return
		}
		if time.Since(time.Unix(0, s.last.Load())) < s.options.Idle {
			continue
		}
		s.logf(logIdle, s.options.Idle)
		s.stop()
		return
	}
}

func (s *server) stop() {
	if s.stopping.CompareAndSwap(false, true) {
		if err := s.listener.Close(); err != nil {
			s.logf("%v", err)
		}
	}
}

func (s *server) accept() error {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			if s.stopping.Load() {
				return s.removeSocket()
			}
			return errors.Join(fmt.Errorf(errAccept, s.socket, err), s.removeSocket())
		}
		s.last.Store(time.Now().UnixNano())
		s.handlers.Go(func() { s.handle(conn) })
	}
}

func (s *server) removeSocket() error {
	if err := os.Remove(s.socket); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf(errRemove, s.socket, err)
	}
	return nil
}

func (s *server) handle(conn net.Conn) {
	r := s.answer(conn)
	if err := errors.Join(gob.NewEncoder(conn).Encode(r), conn.Close()); err != nil {
		s.logf("%v", err)
	}
}

func failed(err error) reply { return reply{Kind: errorReply, Error: err.Error()} }

func (s *server) answer(conn net.Conn) reply {
	if err := conn.SetDeadline(time.Now().Add(replyTimeout)); err != nil {
		return failed(err)
	}
	decoder := gob.NewDecoder(conn)
	var version string
	if err := decoder.Decode(&version); err != nil {
		return failed(fmt.Errorf(errRequest, err))
	}
	if version != s.options.Version {
		return failed(fmt.Errorf(errVersion, s.options.Version, version))
	}
	var m message
	if err := decoder.Decode(&m); err != nil {
		return failed(fmt.Errorf(errRequest, err))
	}
	switch m.Kind {
	case stopMessage:
		s.stop()
		return reply{Kind: stoppedReply}
	case queryMessage:
		return s.query(m)
	case outcomesMessage:
		return s.outcomes(m.Wanted)
	case graphMessage:
		return s.graph(m.Graph)
	}
	return failed(fmt.Errorf(errUnknownKind, m.Kind))
}

func (s *server) outcomes(wanted map[string]outcomes.Sites) reply {
	started := time.Now()
	changed := make([]string, 0, len(wanted))
	for path := range wanted {
		changed = append(changed, filepath.Join(s.root, path))
	}
	if err := s.sync(changed); err != nil {
		return failed(err)
	}
	s.mu.RLock()
	typed, err := s.main.Outcomes(wanted)
	s.mu.RUnlock()
	if err != nil {
		return failed(err)
	}
	s.logf(logTyped, len(wanted), elapsed(started))
	return reply{Kind: outcomesReply, Outcomes: typed}
}

func (s *server) graph(request live.GraphRequest) reply {
	started := time.Now()
	changed := request.ChangedPaths()
	for i, path := range changed {
		changed[i] = filepath.Join(s.root, path)
	}
	if err := s.sync(changed); err != nil {
		return failed(err)
	}
	if err := s.route(request.Routes); err != nil {
		return failed(err)
	}
	s.mu.RLock()
	rendered, err := s.main.Describe(request)
	s.mu.RUnlock()
	if err != nil {
		return failed(err)
	}
	s.logf(logDescribed, elapsed(started))
	return reply{Kind: graphReply, Rendered: rendered}
}

func (s *server) open(sources live.Sources) (*live.Live, error) {
	opened, err := live.Open(s.root, sources, s.store())
	if err != nil || s.listed == nil {
		return opened, err
	}
	if err := opened.Route(*s.listed); err != nil {
		return nil, errors.Join(err, opened.Close())
	}
	return opened, nil
}

func (s *server) route(listed *routes.Routes) error {
	if listed == nil {
		return nil
	}
	s.mu.RLock()
	same := reflect.DeepEqual(s.listed, listed)
	s.mu.RUnlock()
	if same {
		return nil
	}
	started := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range []*live.Live{s.main, s.tested} {
		if l == nil {
			continue
		}
		if err := l.Route(*listed); err != nil {
			return err
		}
	}
	s.listed = listed
	s.logf(logRouted, listed.Source, elapsed(started))
	return nil
}

func (s *server) query(m message) reply {
	if m.Sources == live.WithTests {
		if err := s.develop(); err != nil {
			return failed(err)
		}
	}
	changed := make([]string, len(m.Query.Changes))
	for i, change := range m.Query.Changes {
		changed[i] = filepath.Join(s.root, change.Path)
	}
	if err := s.sync(changed); err != nil {
		return failed(err)
	}
	if err := s.route(m.Routes); err != nil {
		return failed(err)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	answering := s.main
	if m.Sources == live.WithTests {
		answering = s.tested
	}
	if answering == nil {
		return failed(errors.New(errTestedGone))
	}
	answer, err := answering.Answer(m.Query)
	if err != nil {
		return failed(err)
	}
	return reply{Kind: answerReply, Answer: answer}
}
