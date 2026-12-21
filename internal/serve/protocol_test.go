package serve

import (
	"encoding/gob"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stubbedev/opcov/internal/changes"
	"github.com/stubbedev/opcov/internal/consumers"
)

const (
	clientVersion    = "1.0.0"
	serverVersion    = "2.0.0"
	oversizedPath    = 16 << 20
	socketDirPattern = "opcov-serve-"
)

func shortSocket(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", socketDirPattern)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return filepath.Join(dir, localSocket)
}

func TestAClientReadsTheRefusalAfterItsWriteFails(t *testing.T) {
	socket := shortSocket(t)
	listener, err := net.Listen(unixNetwork, socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	refused := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			refused <- err
			return
		}
		var version string
		decodeErr := gob.NewDecoder(conn).Decode(&version)
		refusal := failed(fmt.Errorf(errVersion, serverVersion, version))
		refused <- errors.Join(decodeErr, gob.NewEncoder(conn).Encode(refusal), conn.Close())
	}()
	conn, err := net.Dial(unixNetwork, socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	oversized := consumers.Query{Changes: []changes.File{{Path: strings.Repeat("a", oversizedPath)}}}
	_, err = exchange(conn, clientVersion, message{Kind: queryMessage, Query: oversized})
	if serverErr := <-refused; serverErr != nil {
		t.Fatal(serverErr)
	}
	want := fmt.Sprintf(errServed, fmt.Sprintf(errVersion, serverVersion, clientVersion))
	if err == nil || err.Error() != want {
		t.Errorf("exchange returned %v; want %q", err, want)
	}
}
