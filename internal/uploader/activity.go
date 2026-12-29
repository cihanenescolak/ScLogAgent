package uploader

import (
	"sync"
	"time"
)

// quitMarker is in the line the game logs when it closes (always the last thing it reports).
const quitMarker = "<SystemQuit>"

// gameSilentFor: a game that crashed never logs its quit line. Once its Game.log has not grown for
// this long it counts as closed; the server gives up on such a live session after the same time.
const gameSilentFor = 2 * time.Hour

// Activity knows whether a game is running. The engines of all folders share one: only the primary
// engine sends heartbeats, but the server needs them while a game runs in any folder.
type Activity struct {
	mu   sync.Mutex
	open map[string]time.Time // channel → when its Game.log last grew; absent = game closed
}

func (a *Activity) grew(channel string, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.open == nil {
		a.open = map[string]time.Time{}
	}
	a.open[channel] = now
}

func (a *Activity) closed(channel string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.open, channel)
}

// Running reports whether a game is open in any folder. Silence alone does not mean it is closed:
// the game's main menu writes almost nothing.
func (a *Activity) Running(now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, t := range a.open {
		if now.Sub(t) < gameSilentFor {
			return true
		}
	}
	return false
}
