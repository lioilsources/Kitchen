package escpos

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestSamples replays every captured print job in testdata against its expected result.
// A new sample is added by: go run ./tools/escpos-parse -add <name> <capture.bin>
func TestSamples(t *testing.T) {
	bins, err := filepath.Glob("testdata/*.bin")
	if err != nil {
		t.Fatal(err)
	}
	if len(bins) == 0 {
		t.Fatal("no samples in testdata")
	}
	for _, bin := range bins {
		name := strings.TrimSuffix(filepath.Base(bin), ".bin")
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(bin)
			if err != nil {
				t.Fatal(err)
			}
			js, err := os.ReadFile(strings.TrimSuffix(bin, ".bin") + ".json")
			if err != nil {
				t.Fatalf("sample without expected result: %v", err)
			}
			var want Golden
			if err := json.Unmarshal(js, &want); err != nil {
				t.Fatal(err)
			}
			p, err := want.Settings.Parser()
			if err != nil {
				t.Fatal(err)
			}
			got := ParseJob(p, raw)
			for i := range got {
				got[i].Raw = ""
			}
			if !reflect.DeepEqual(got, want.Bons) {
				g, _ := MarshalGolden(want.Settings, got)
				t.Errorf("parser result differs from %s.json\n got: %s\nwant: %s", name, g, js)
			}
		})
	}
}

// The file written by -add must read back as the same result (a stored sample is its own test).
func TestGoldenRoundTrip(t *testing.T) {
	set := Settings{Charset: "cp852"}
	p, _ := set.Parser()
	job := append(append(sampleBon("7"), rasterBon()...), sampleBon("12")...)
	res := ParseJob(p, job)
	if len(res) != 3 || !res[0].OK || res[1].OK || !res[1].Raster || !res[2].OK || res[2].Table != "12" {
		t.Fatalf("ParseJob = %+v", res)
	}
	js, err := MarshalGolden(set, res)
	if err != nil {
		t.Fatal(err)
	}
	var back Golden
	if err := json.Unmarshal(js, &back); err != nil {
		t.Fatal(err)
	}
	for i := range res {
		res[i].Raw = ""
	}
	if back.Settings != set || !reflect.DeepEqual(back.Bons, res) {
		t.Errorf("round trip changed the result:\n%s", js)
	}
}

// OnJob hands tools/escpos-capture the print job exactly as the POS sent it.
func TestProxyOnJobGetsRawBytes(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	parser, _ := NewParser("", "", "", "", "")
	jobs := make(chan []byte, 1)
	proxy := &Proxy{Listen: addr, Parser: parser, OnJob: func(raw []byte) { jobs <- append([]byte(nil), raw...) }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- proxy.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	want := append(sampleBon("3"), rasterBon()...)
	var c net.Conn
	waitFor(t, "proxy to listen", func() bool {
		var err error
		c, err = net.Dial("tcp", addr)
		return err == nil
	})
	c.Write(want)
	c.Close()
	select {
	case got := <-jobs:
		if !bytes.Equal(got, want) {
			t.Errorf("OnJob got %d bytes, want %d", len(got), len(want))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("OnJob was not called")
	}
}
