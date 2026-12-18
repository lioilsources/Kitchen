package tts

import (
	"context"
	"encoding/binary"
	"sync"
	"testing"
	"time"
)

type recSpeaker struct {
	mu   sync.Mutex
	said []string
}

func (r *recSpeaker) Speak(_ context.Context, text string, started func()) error {
	started()
	r.mu.Lock()
	r.said = append(r.said, text)
	r.mu.Unlock()
	return nil
}
func (r *recSpeaker) Tone(context.Context) error { return nil }

func (r *recSpeaker) get() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.said...)
}

func TestAnnouncerPriorityAndCoalescing(t *testing.T) {
	sp := &recSpeaker{}
	a := NewAnnouncer(sp, 50*time.Millisecond, nil)
	a.Say(Announcement{Kind: KindNewOrder, Text: "nová 1"})
	a.Say(Announcement{Kind: KindNewOrder, Text: "nová 2"})
	a.Say(Announcement{Kind: KindPassAging, Text: "stárne A", Key: "aging:1"})
	a.Say(Announcement{Kind: KindPassAging, Text: "stárne B", Key: "aging:1"}) // nahradí A
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)
	deadline := time.Now().Add(2 * time.Second)
	for len(sp.get()) < 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	got := sp.get()
	want := []string{"stárne B", "nová 1", "nová 2"}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("said %q, want %q", got, want)
	}
}

// slowSpeaker needs a while before audio starts, like a synthesizer on a small machine.
type slowSpeaker struct{ synth time.Duration }

func (s slowSpeaker) Speak(_ context.Context, _ string, started func()) error {
	time.Sleep(s.synth)
	started()
	return nil
}
func (slowSpeaker) Tone(context.Context) error { return nil }

// Under load an announcement waits for the gap after the previous one. The stats keep that wait apart from the
// synthesis, otherwise a busy service would look like a slow voice.
func TestVoiceStatsSeparateQueueFromSynthesis(t *testing.T) {
	const synth, gap = 30 * time.Millisecond, 200 * time.Millisecond
	a := NewAnnouncer(slowSpeaker{synth: synth}, gap, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)
	waitSpoken := func(n int) VoiceStats {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if v := a.Voice(); v.Spoken >= n {
				return v
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("announcement %d was not spoken, stats %+v", n, a.Voice())
		return VoiceStats{}
	}
	a.Say(Announcement{Kind: KindComplete, Text: "první"})
	a.Say(Announcement{Kind: KindComplete, Text: "druhá"})
	first := waitSpoken(1)
	if first.SynthMS < synth.Milliseconds() || first.QueueMS > 100 {
		t.Errorf("first: synth %d ms (want ≥ %d), queue %d ms (want about 0)", first.SynthMS, synth.Milliseconds(), first.QueueMS)
	}
	second := waitSpoken(2)
	if second.QueueMS < (gap - 50*time.Millisecond).Milliseconds() {
		t.Errorf("second waited %d ms in the queue, want about the %s gap", second.QueueMS, gap)
	}
	if second.SynthMS < synth.Milliseconds() || second.SynthMS > second.LatencyMS || second.SynthMS >= gap.Milliseconds() {
		t.Errorf("second: synth %d ms must not include the queue wait (latency %d ms)", second.SynthMS, second.LatencyMS)
	}
	if got := second.QueueMS + second.SynthMS; got < second.LatencyMS-2 || got > second.LatencyMS+2 {
		t.Errorf("queue %d + synth %d ≠ latency %d", second.QueueMS, second.SynthMS, second.LatencyMS)
	}
}

func TestQuietSkipsVoiceButNotifies(t *testing.T) {
	sp := &recSpeaker{}
	var notified []string
	a := NewAnnouncer(sp, 0, func(an Announcement) { notified = append(notified, an.Text) })
	a.SetQuiet(true)
	a.Say(Announcement{Kind: KindComplete, Text: "Stůl sedm, kompletní."})
	if len(notified) != 1 {
		t.Errorf("quiet mode must still notify displays, got %v", notified)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	a.Run(ctx)
	if len(sp.get()) != 0 {
		t.Errorf("quiet mode spoke: %v", sp.get())
	}
}

func TestPCM(t *testing.T) {
	data := []byte{1, 0, 2, 0, 3, 0}
	wav := []byte("RIFF\x00\x00\x00\x00WAVE")
	fmtChunk := make([]byte, 16)
	binary.LittleEndian.PutUint16(fmtChunk[0:], 1)
	binary.LittleEndian.PutUint16(fmtChunk[2:], 1)
	binary.LittleEndian.PutUint32(fmtChunk[4:], 22050)
	binary.LittleEndian.PutUint16(fmtChunk[14:], 16)
	wav = append(wav, []byte("fmt \x10\x00\x00\x00")...)
	wav = append(wav, fmtChunk...)
	wav = append(wav, []byte("LIST\x03\x00\x00\x00abc\x00")...) // lichá délka + padding
	wav = append(wav, []byte("data\x06\x00\x00\x00")...)
	wav = append(wav, data...)
	pcm, rate, ch, err := PCM(wav)
	if err != nil || rate != 22050 || ch != 1 || string(pcm) != string(data) {
		t.Fatalf("PCM = %v %d %d %v", pcm, rate, ch, err)
	}
}

// Wait-to-claim lines of one station share a key. While the minimum gap holds the queue back, a
// newer line replaces the older one, so the speaker names the station once, with the latest count.
func TestWaitClaimLinesOfOneStationCoalesce(t *testing.T) {
	sp := &recSpeaker{}
	a := NewAnnouncer(sp, 50*time.Millisecond, nil)
	a.Say(Announcement{Kind: KindWaitClaim, Key: "claim:gril", Table: "7", Text: WaitClaim("7", "Gril")})
	for n := 2; n <= 5; n++ {
		a.Say(Announcement{Kind: KindWaitClaim, Key: "claim:gril", Text: WaitClaimStation("Gril", n)})
	}
	a.Say(Announcement{Kind: KindWaitClaim, Key: "claim:teple", Table: "3", Text: WaitClaim("3", "Teplá")})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Run(ctx)
	deadline := time.Now().Add(2 * time.Second)
	for len(sp.get()) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(150 * time.Millisecond) // nothing else may follow
	got := sp.get()
	want := []string{"Gril, čeká pět stolů.", "Stůl tři, teplá, čeká na kuchaře."}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("said %q, want %q", got, want)
	}
}
