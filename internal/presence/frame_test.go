//go:build windows

package presence

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"testing"
)

// pipe behaves like the Discord IPC stream: written frames are captured, and
// reads come from a canned queue of replies.
type pipe struct {
	reads  bytes.Buffer
	writes bytes.Buffer
}

func (p *pipe) Read(b []byte) (int, error)  { return p.reads.Read(b) }
func (p *pipe) Write(b []byte) (int, error) { return p.writes.Write(b) }

func replies(evts ...string) *bytes.Buffer {
	var b bytes.Buffer
	for _, evt := range evts {
		frame, _ := Frame(1, map[string]any{"cmd": "DISPATCH", "evt": evt})
		b.Write(frame)
	}
	return &b
}

func frames(t *testing.T, data []byte) []struct {
	op   uint32
	body map[string]any
} {
	t.Helper()
	var out []struct {
		op   uint32
		body map[string]any
	}
	for len(data) > 0 {
		if len(data) < 8 {
			t.Fatalf("short frame header: %d bytes left", len(data))
		}
		op := binary.LittleEndian.Uint32(data[0:4])
		n := int(binary.LittleEndian.Uint32(data[4:8]))
		if n < 0 || 8+n > len(data) {
			t.Fatalf("frame length %d exceeds buffer %d", n, len(data))
		}
		var body map[string]any
		if err := json.Unmarshal(data[8:8+n], &body); err != nil {
			t.Fatalf("frame body is not JSON: %v", err)
		}
		out = append(out, struct {
			op   uint32
			body map[string]any
		}{op, body})
		data = data[8+n:]
	}
	return out
}

func TestHandshakeAndActivityFrames(t *testing.T) {
	// One reply per op: handshake, then one per Set.
	p := &pipe{reads: *replies("READY", "", "")}
	c := newClient(p, "1234567890")
	if err := c.handshake(); err != nil {
		t.Fatal(err)
	}
	act := &Activity{
		Platform: "YouTube", ID: "aqz-KE-bpKQ", Title: "Big Buck Bunny",
		Channel: "Blender", URL: "https://www.youtube.com/watch?v=aqz-KE-bpKQ",
		Start: 1700000000, Position: 42, Duration: 600,
	}
	if err := c.Set(act); err != nil {
		t.Fatal(err)
	}
	if err := c.Set(nil); err != nil {
		t.Fatal(err)
	}

	got := frames(t, p.writes.Bytes())
	if len(got) != 3 {
		t.Fatalf("want 3 frames (handshake, set, clear), got %d", len(got))
	}
	if got[0].op != 0 {
		t.Fatalf("handshake opcode %d", got[0].op)
	}
	if got[0].body["client_id"] != "1234567890" || got[0].body["v"] != float64(1) {
		t.Fatalf("handshake body wrong: %v", got[0].body)
	}

	if got[1].op != 1 || got[1].body["cmd"] != "SET_ACTIVITY" {
		t.Fatalf("activity frame wrong: op=%d body=%v", got[1].op, got[1].body)
	}
	args, ok := got[1].body["args"].(map[string]any)
	if !ok {
		t.Fatalf("activity frame has no args: %v", got[1].body)
	}
	if pid, _ := args["pid"].(float64); int(pid) != os.Getpid() {
		t.Fatalf("pid %v, want %d", args["pid"], os.Getpid())
	}
	card, ok := args["activity"].(map[string]any)
	if !ok {
		t.Fatalf("activity missing: %v", args)
	}
	if card["type"] != float64(3) {
		t.Fatalf("activity type %v, want 3 (Watching)", card["type"])
	}
	if card["details"] != "Big Buck Bunny" || card["state"] != "Blender" {
		t.Fatalf("card text wrong: %v", card)
	}
	ts, _ := card["timestamps"].(map[string]any)
	if start, _ := ts["start"].(float64); int64(start) != 1700000000 {
		t.Fatalf("start timestamp %v", ts)
	}
	if _, has := card["assets"]; has {
		t.Fatalf("card carries assets with no image: %v", card)
	}

	if got[2].op != 1 {
		t.Fatalf("clear opcode %d", got[2].op)
	}
	clearArgs, _ := got[2].body["args"].(map[string]any)
	if clearArgs["activity"] != nil {
		t.Fatalf("clear did not null the activity: %v", clearArgs)
	}
}

// Discord accepts only its own activity keys; small_text belongs inside assets
// and needs an image. A paused card says so in its state line and stops the
// elapsed clock instead.
func TestPausedCardSaysPausedAndStopsTheClock(t *testing.T) {
	p := &pipe{reads: *replies("READY", "")}
	c := newClient(p, "1")
	if err := c.handshake(); err != nil {
		t.Fatal(err)
	}
	act := &Activity{Platform: "YouTube", Channel: "Blender", Title: "T", Start: 1, Paused: true}
	if err := c.Set(act); err != nil {
		t.Fatal(err)
	}
	got := frames(t, p.writes.Bytes())
	card := got[1].body["args"].(map[string]any)["activity"].(map[string]any)
	if card["state"] != "Paused · Blender" {
		t.Fatalf("pause not shown on the card: %v", card)
	}
	if _, has := card["timestamps"]; has {
		t.Fatalf("a paused card kept the elapsed clock: %v", card)
	}
	for key := range card {
		switch key {
		case "type", "details", "state", "timestamps":
		default:
			t.Fatalf("card carries a key Discord does not accept at this level: %q", key)
		}
	}
}

func TestSetReportsDiscordError(t *testing.T) {
	var reads bytes.Buffer
	ready, _ := Frame(1, map[string]any{"cmd": "DISPATCH", "evt": "READY"})
	refused, _ := Frame(1, map[string]any{"cmd": "SET_ACTIVITY", "evt": "ERROR", "data": map[string]any{"message": "child \"activity\" fails"}})
	reads.Write(ready)
	reads.Write(refused)
	c := newClient(&pipe{reads: reads}, "1")
	if err := c.handshake(); err != nil {
		t.Fatal(err)
	}
	if err := c.Set(&Activity{Title: "T"}); err == nil {
		t.Fatal("a refused activity was reported as shown")
	}
}

func TestFrameHeaderMatchesBody(t *testing.T) {
	f, err := Frame(1, map[string]any{"cmd": "SET_ACTIVITY"})
	if err != nil {
		t.Fatal(err)
	}
	if binary.LittleEndian.Uint32(f[0:4]) != 1 {
		t.Fatal("opcode not written")
	}
	if int(binary.LittleEndian.Uint32(f[4:8])) != len(f)-8 {
		t.Fatalf("length field %d, body %d", binary.LittleEndian.Uint32(f[4:8]), len(f)-8)
	}
}

func TestHandshakeRejectsDiscordError(t *testing.T) {
	p := &pipe{reads: *replies("ERROR")}
	c := newClient(p, "bad")
	if err := c.handshake(); err == nil {
		t.Fatal("ERROR event accepted as a handshake")
	}
}
