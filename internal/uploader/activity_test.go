package uploader

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/cihanenescolak/ScLogAgent/internal/tail"
)

const quitLine = "<2026-11-15T16:08:00.000Z> [Notice] <SystemQuit> CSystem::Quit invoked with - cause=30016, reason=Quit via console command\r\n"

func TestActivityFollowsTheGame(t *testing.T) {
	te := newEnv(t)
	ctx := context.Background()
	tl := tail.New(te.eng.GameLog(), te.eng.Filter().Session)
	var ls liveSession
	ls.reset()
	poll := func() {
		t.Helper()
		if _, err := te.eng.pollOnce(ctx, tl, &ls); err != nil {
			t.Fatal(err)
		}
	}
	running := func(want bool, when string) {
		t.Helper()
		if got := te.eng.Activity.Running(time.Now()); got != want {
			t.Fatalf("%s: running = %v", when, got)
		}
	}

	poll()
	running(false, "no Game.log")
	writeGameLog(t, te, logText(sessionID(1), 2), false)
	poll()
	running(true, "game started")
	poll()
	running(true, "main menu, nothing new in the log")
	if !te.eng.Activity.Running(time.Now().Add(gameSilentFor - time.Minute)) {
		t.Fatal("silence below the limit must not count as closed")
	}
	if te.eng.Activity.Running(time.Now().Add(gameSilentFor + time.Minute)) {
		t.Fatal("a crashed game must count as closed after the limit")
	}
	writeGameLog(t, te, quitLine, true)
	poll()
	running(false, "game quit")
	writeGameLog(t, te, "last words\r\n", true)
	poll()
	running(false, "lines after the quit line")

	// The next start writes a new log to the same path.
	writeGameLog(t, te, logText(sessionID(2), 1), false)
	poll()
	running(true, "next session")
	if err := os.Remove(te.eng.GameLog()); err != nil {
		t.Fatal(err)
	}
	poll()
	running(false, "log gone")
}

func TestOldLogOfAClosedGameIsNotRunning(t *testing.T) {
	te := newEnv(t)
	tl := tail.New(te.eng.GameLog(), te.eng.Filter().Session)
	var ls liveSession
	ls.reset()
	writeGameLog(t, te, logText(sessionID(1), 2)+quitLine, false)
	if _, err := te.eng.pollOnce(context.Background(), tl, &ls); err != nil {
		t.Fatal(err)
	}
	if te.eng.Activity.Running(time.Now()) {
		t.Fatal("the client started after the game was closed")
	}
}

func TestHeartbeatDue(t *testing.T) {
	e := &Engine{}
	e.defaults()
	now := time.Now()
	if !e.heartbeatDue(now) {
		t.Fatal("no heartbeat answered yet: due")
	}
	e.lastBeat = now
	for min, want := range map[int]bool{1: false, 2: false, 3: false, 4: false, 5: true, 6: true} {
		// tickers are never exact: a little early must not cost a whole round
		if got := e.heartbeatDue(now.Add(time.Duration(min)*time.Minute - 50*time.Millisecond)); got != want {
			t.Fatalf("idle, minute %d: due = %v", min, got)
		}
	}
	// A game in the other folder keeps the full rate, although this folder's game is closed.
	e.Activity.closed("")
	e.Activity.grew("PTU", now)
	if !e.heartbeatDue(now.Add(time.Minute)) {
		t.Fatal("PTU running: due every minute")
	}
	e.Activity.closed("PTU")
	if e.heartbeatDue(now.Add(time.Minute)) {
		t.Fatal("PTU closed again: idle rate")
	}
}

func TestLiveSlowsHeartbeatsDownWhenTheGameCloses(t *testing.T) {
	te := newEnv(t)
	te.eng.HeartbeatInterval, te.eng.IdleHeartbeat = 20*time.Millisecond, time.Hour
	writeGameLog(t, te, logText(sessionID(1), 1), false)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- te.eng.Live(ctx) }()
	const path = "/api/agent/heartbeat"
	waitFor(t, func() bool { return te.srv.count(path) >= 5 })

	writeGameLog(t, te, quitLine, true)
	waitFor(t, func() bool { return !te.eng.Activity.Running(time.Now()) })
	time.Sleep(60 * time.Millisecond) // one that was already on its way
	n := te.srv.count(path)
	time.Sleep(300 * time.Millisecond) // 15 ticks
	if got := te.srv.count(path); got != n {
		t.Fatalf("%d heartbeats while no game runs", got-n)
	}
	writeGameLog(t, te, logText(sessionID(2), 1), false)
	waitFor(t, func() bool { return te.srv.count(path) >= n+5 })
	cancel()
	<-done
}
