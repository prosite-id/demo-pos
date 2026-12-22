package auth

import (
	"strings"
	"sync"
	"time"
)

const (
	baseLockout   = 5 * time.Minute
	maxLockout    = 24 * time.Hour
	forgetAfter   = time.Hour // entri tanpa kegagalan baru selama ini dibuang (termasuk tingkat eskalasinya)
	maxLimitKeys  = 10000
	sweepInterval = time.Minute
)

type entry struct {
	count int
	level int // naik tiap kali terkunci: durasi kunci berlipat dua, maksimum 24 jam
	until time.Time
	last  time.Time
}

// limiter membatasi percobaan gagal per kunci. Ukurannya dibatasi: entri kedaluwarsa disapu berkala
// dan entri yang sedang terkunci tidak pernah diusir oleh kunci baru.
// Format kunci: "jenis|bagian1|bagian2"; bagian tidak boleh memuat "|".
type limiter struct {
	mu        sync.Mutex
	now       func() time.Time
	m         map[string]*entry
	lastSweep time.Time
}

func newLimiter(now func() time.Time) *limiter {
	return &limiter{now: now, m: map[string]*entry{}}
}

func (l *limiter) locked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.m[key]
	return e != nil && l.now().Before(e.until)
}

// fail mencatat satu kegagalan; setelah max kegagalan beruntun kunci terkunci dengan durasi yang eskalatif.
func (l *limiter) fail(key string, max int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweepLocked(now)
	e := l.m[key]
	if e == nil {
		if len(l.m) >= maxLimitKeys {
			return // penuh oleh entri aktif; jangan tumbuh lagi
		}
		e = &entry{}
		l.m[key] = e
	}
	e.last = now
	e.count++
	if e.count >= max {
		e.count = 0
		d := baseLockout << e.level
		if d > maxLockout || d <= 0 {
			d = maxLockout
		} else {
			e.level++
		}
		e.until = now.Add(d)
	}
}

func (l *limiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.m, key)
}

// clearUser menghapus semua kunci yang memuat username (jalur pemulihan oleh Owner).
func (l *limiter) clearUser(username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k := range l.m {
		for _, part := range strings.Split(k, "|")[1:] {
			if part == username {
				delete(l.m, k)
				break
			}
		}
	}
}

func (l *limiter) sweepLocked(now time.Time) {
	if now.Sub(l.lastSweep) < sweepInterval && len(l.m) < maxLimitKeys {
		return
	}
	l.lastSweep = now
	for k, e := range l.m {
		if !now.Before(e.until) && now.Sub(e.last) > forgetAfter {
			delete(l.m, k)
		}
	}
	if len(l.m) >= maxLimitKeys { // masih penuh: buang yang tidak sedang terkunci
		for k, e := range l.m {
			if !now.Before(e.until) {
				delete(l.m, k)
			}
		}
	}
}
