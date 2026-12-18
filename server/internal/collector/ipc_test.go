package collector

import (
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

func TestOfflineDiskStreamOverIPC(t *testing.T) {
	c, _ := newTestCollector(t, baseResp(sataHDDLsblk, "ACTIVE"))
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()
	_ = clientConn.SetDeadline(time.Now().Add(5 * time.Second))
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		handleConn(c, serverConn)
	}()
	encodeDone := make(chan error, 1)
	go func() {
		encodeDone <- json.NewEncoder(clientConn).Encode(request{
			Op: "offline", ID: "sda", Stream: true,
			ConfirmRaid: false, ConfirmBusyIO: false,
		})
	}()

	var steps []string
	result, err := readStream(json.NewDecoder(clientConn), func(step, detail string) {
		steps = append(steps, step+":"+detail)
	})
	if err != nil {
		t.Fatalf("read stream: %v", err)
	}
	if err := <-encodeDone; err != nil {
		t.Fatalf("encode request: %v", err)
	}
	if result == nil || !result.OK || result.Power == nil || !result.Power.OK {
		t.Fatalf("bad result: %+v", result)
	}
	if len(steps) < 3 || steps[0][:4] != "sync" || steps[len(steps)-1][:7] != "offline" {
		t.Fatalf("unexpected streamed steps: %v", steps)
	}
	_ = clientConn.Close()
	select {
	case <-serverDone:
	case <-time.After(time.Second):
		t.Fatal("IPC handler did not finish")
	}
}

func TestIPCGetMissingReturnsNilDiskNotErrorAndPreservesErrDetail(t *testing.T) {
	c, _ := newTestCollector(t, baseResp(sataHDDLsblk, "ACTIVE"))
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()
	go handleConn(c, serverConn)

	if err := json.NewEncoder(clientConn).Encode(request{Op: "get", ID: "sdz"}); err != nil {
		t.Fatal(err)
	}
	var resp response
	if err := json.NewDecoder(clientConn).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if !resp.OK || resp.Disk != nil {
		t.Fatalf("missing disk IPC resp=%+v want OK=true Disk=nil", resp)
	}

	// clientError must preserve both sentinel identity and detailed error text.
	err := clientError(&response{OK: false, ErrKind: "disk_busy", Error: "检测到该盘正在读写（IO 计数 10 → 20 正在增长）"})
	if !strings.Contains(err.Error(), "10 → 20") {
		t.Fatalf("clientError discarded detail text: %v", err)
	}
	if ErrKind(err) != "disk_busy" {
		t.Fatalf("clientError lost sentinel identity: kind=%q", ErrKind(err))
	}
}
