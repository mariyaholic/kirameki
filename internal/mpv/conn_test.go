package mpv

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// serve answers each get_property request with the value in replies. A name
// that is not in the map gets null.
func serve(t *testing.T, c net.Conn, replies map[string]string) {
	t.Helper()
	sc := bufio.NewScanner(c)
	for sc.Scan() {
		var req struct {
			Command []any `json:"command"`
			ID      int64 `json:"request_id"`
		}
		if json.Unmarshal(sc.Bytes(), &req) != nil || len(req.Command) < 2 {
			return
		}
		name, _ := req.Command[1].(string)
		value, ok := replies[name]
		if !ok {
			value = "null"
		}
		fmt.Fprintf(c, `{"data":%s,"request_id":%d,"error":"success"}`+"\n", value, req.ID)
	}
}

func TestConnReadsAWholeState(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	go serve(t, server, map[string]string{
		"media-title": `"Big Buck Bunny"`,
		"path":        `"https://www.youtube.com/watch?v=aqz-KE-bpKQ"`,
		"time-pos":    "30",
		"duration":    "600",
		"pause":       "true",
	})

	c := newConn(client)
	st, err := c.State()
	if err != nil {
		t.Fatal(err)
	}
	if st.Title != "Big Buck Bunny" || st.Position != 30 || st.Duration != 600 || !st.Paused {
		t.Fatalf("state wrong: %+v", st)
	}
	if st.Path != "https://www.youtube.com/watch?v=aqz-KE-bpKQ" {
		t.Fatalf("path wrong: %q", st.Path)
	}
}

func TestConnReportsAnErrorReply(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	go func() {
		sc := bufio.NewScanner(server)
		if sc.Scan() {
			_, _ = fmt.Fprint(server, `{"request_id":1,"error":"property not found"}`+"\n")
		}
	}()

	c := newConn(client)
	if err := c.Set("get_property", "nope"); err == nil {
		t.Fatal("an error reply was reported as success")
	}
}

func TestConnTimesOutWithoutAReply(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	// Read the request so the write can finish, then stay silent.
	go func() {
		buf := make([]byte, 256)
		_, _ = server.Read(buf)
	}()

	c := newConn(client)
	start := time.Now()
	if _, err := c.request(50*time.Millisecond, "get_property", "media-title"); err == nil {
		t.Fatal("a silent player was not reported as a timeout")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("timeout took %v", elapsed)
	}
}

func TestConnSkipsAStaleReply(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	go func() {
		sc := bufio.NewScanner(server)
		if sc.Scan() {
			// A reply for a different request must not satisfy this one.
			_, _ = fmt.Fprint(server, `{"data":"wrong","request_id":99,"error":"success"}`+"\n")
			_, _ = fmt.Fprint(server, `{"data":"right","request_id":1,"error":"success"}`+"\n")
		}
	}()

	c := newConn(client)
	got, err := c.request(time.Second, "get_property", "media-title")
	if err != nil {
		t.Fatal(err)
	}
	if got != "right" {
		t.Fatalf("stale reply won: %v", got)
	}
}

// TestDialedPipeTimesOutWhenMpvNeverAnswers holds a real named pipe open
// without replying. Before openPipe the read had no deadline and this hung.
func TestDialedPipeTimesOutWhenMpvNeverAnswers(t *testing.T) {
	name := `\\.\pipe\kirameki-mpv-test-` + fmt.Sprint(time.Now().UnixNano())
	path, _ := windows.UTF16PtrFromString(name)
	server, err := windows.CreateNamedPipe(path, windows.PIPE_ACCESS_DUPLEX,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT, 1, 4096, 4096, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(server)
	f, err := openPipe(name)
	if err != nil {
		t.Fatal(err)
	}
	c := newConn(f)
	defer c.Close()
	done := make(chan error, 1)
	go func() {
		_, err := c.request(200*time.Millisecond, "get_property", "media-title")
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("request succeeded with no reply")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("request ignored its deadline")
	}
}
