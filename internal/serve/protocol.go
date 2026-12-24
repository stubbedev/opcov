package serve

import (
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/live"
	"github.com/stubbedev/opcov/internal/local"
	"github.com/stubbedev/opcov/internal/oserror"
	"github.com/stubbedev/opcov/internal/outcomes"
	"github.com/stubbedev/opcov/internal/routes"
)

const (
	runtimeDirectory = "XDG_RUNTIME_DIR"
	localSocket      = "serve-go.sock"
	socketPattern    = "opcov-go-%s.sock"
	digestBytes      = 8
	maxSocketLinux   = 107
	maxSocketDarwin  = 103
	darwin           = "darwin"
	unixNetwork      = "unix"
	replyTimeout     = 15 * time.Minute

	errResolve      = "cannot resolve %s: %w"
	errSocketLength = "the socket path %s is longer than a Unix socket allows; set %s to a short private directory"
	errSend         = "cannot send to opcov serve: %w"
	errNoReply      = "no reply from opcov serve: %w"
	errServed       = "opcov serve: %s"
	errNotAnswered  = "opcov serve stopped instead of answering"
	errNotStopped   = "opcov serve answered instead of stopping"
	errNotDescribed = "opcov serve did not describe the change"
	errNotTyped     = "opcov serve did not type the outcomes"
	errVersion      = "opcov serve %s cannot answer opcov %s: restart opcov serve"
	errRequest      = "cannot read the request: %v"
)

type messageKind uint8

const (
	queryMessage messageKind = iota
	stopMessage
	outcomesMessage
	graphMessage
)

type message struct {
	Kind    messageKind
	Query   consumers.Query
	Routes  *routes.Routes
	Sources live.Sources
	Wanted  map[string]outcomes.Sites
	Graph   live.GraphRequest
}

type replyKind uint8

const (
	answerReply replyKind = iota
	stoppedReply
	errorReply
	outcomesReply
	graphReply
)

type reply struct {
	Kind     replyKind
	Answer   live.Answer
	Outcomes map[string]outcomes.Outcomes
	Rendered []byte
	Error    string
}

func Canonical(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf(errResolve, root, &oserror.Error{Err: err})
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf(errResolve, root, &oserror.Error{Err: err})
	}
	return resolved, nil
}

func SocketPath(root string) (string, error) {
	root, err := Canonical(root)
	if err != nil {
		return "", err
	}
	path := local.Path(root, localSocket)
	if directory := os.Getenv(runtimeDirectory); directory != "" {
		digest := sha256.Sum256([]byte(root))
		path = filepath.Join(directory, fmt.Sprintf(socketPattern, hex.EncodeToString(digest[:digestBytes])))
	}
	limit := maxSocketLinux
	if runtime.GOOS == darwin {
		limit = maxSocketDarwin
	}
	if len(path) > limit {
		return "", socketLengthError{path: path}
	}
	return path, nil
}

type socketLengthError struct {
	path string
}

func (e socketLengthError) Error() string {
	return fmt.Sprintf(errSocketLength, e.path, runtimeDirectory)
}

func exchange(conn net.Conn, version string, m message) (reply, error) {
	var r reply
	if err := conn.SetDeadline(time.Now().Add(replyTimeout)); err != nil {
		return r, fmt.Errorf(errSend, err)
	}
	encoder := gob.NewEncoder(conn)
	sendErr := encoder.Encode(version)
	if sendErr == nil {
		sendErr = encoder.Encode(m)
	}
	if err := gob.NewDecoder(conn).Decode(&r); err != nil {
		if sendErr != nil {
			return r, errors.Join(fmt.Errorf(errSend, sendErr), fmt.Errorf(errNoReply, err))
		}
		return r, fmt.Errorf(errNoReply, err)
	}
	if r.Kind == errorReply {
		return r, fmt.Errorf(errServed, r.Error)
	}
	return r, nil
}

func dial(root string) (net.Conn, bool, error) {
	socket, err := SocketPath(root)
	if errors.As(err, new(socketLengthError)) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	conn, running := connect(socket)
	return conn, running, nil
}

func connect(socket string) (net.Conn, bool) {
	conn, err := net.Dial(unixNetwork, socket)
	return conn, err == nil
}

func send(root, version string, m message, want replyKind, unexpected string) (reply, bool, error) {
	conn, running, err := dial(root)
	if err != nil || !running {
		return reply{}, false, err
	}
	r, err := exchange(conn, version, m)
	if err = errors.Join(err, conn.Close()); err != nil {
		return reply{}, false, err
	}
	if r.Kind != want {
		return reply{}, false, errors.New(unexpected)
	}
	return r, true, nil
}

func Ask(root, version string, query consumers.Query, declared *routes.Routes, sources live.Sources) (live.Answer, bool, error) {
	m := message{Kind: queryMessage, Query: query, Routes: declared, Sources: sources}
	r, served, err := send(root, version, m, answerReply, errNotAnswered)
	return r.Answer, served, err
}

func Outcomes(root, version string, wanted map[string]outcomes.Sites) (map[string]outcomes.Outcomes, bool, error) {
	r, served, err := send(root, version, message{Kind: outcomesMessage, Wanted: wanted}, outcomesReply, errNotTyped)
	return r.Outcomes, served, err
}

func Graph(root, version string, request live.GraphRequest) ([]byte, bool, error) {
	r, served, err := send(root, version, message{Kind: graphMessage, Graph: request}, graphReply, errNotDescribed)
	return r.Rendered, served, err
}

func Stop(root, version string) (bool, error) {
	_, stopped, err := send(root, version, message{Kind: stopMessage}, stoppedReply, errNotStopped)
	return stopped, err
}
