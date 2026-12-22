package auth

import (
	"strings"
	"sync"
	"time"
)

const (
	baseLockout   = 5 * time.Minute
	maxLockout    = 24 * time.Hour
	forgetAfter   = time.Hour // entri tanpa percobaan baru selama ini dibuang (termasuk tingkat eskalasinya)
	maxLimitKeys  = 10000
	sweepInterval = time.Minute
)

type entry struct {
	count int
	level int // naik tiap kali terkunci (hanya kunci eskalatif): durasi berlipat dua, maksimum 24 jam
	until time.Time
	last  time.Time
}

// limiter membatasi percobaan per kunci. Ukurannya dibatasi: entri kedaluwarsa disapu berkala dan
// entri yang sedang terkunci tidak pernah diusir oleh kunci baru.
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

// remaining mengembalikan sisa waktu kunci (0 bila tidak terkunci).
func (l *limiter) remaining(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.remainingLocked(key)
}

func (l *limiter) remainingLocked(key string) time.Duration {
	if e := l.m[key]; e != nil {
		if d := e.until.Sub(l.now()); d > 0 {
			return d
		}
	}
	return 0
}

// reserve mencatat satu percobaan SEBELUM verifikasi secara atomik, sehingga permintaan paralel tidak
// bisa melewati batas max. Bila kunci sedang terkunci mengembalikan sisa waktunya dan percobaan tidak
// dicatat. Mencapai max percobaan beruntun memasang kunci eskalatif (5 menit, lalu berlipat dua).
// Verifikasi yang berhasil wajib memanggil reset.
func (l *limiter) reserve(key string, max int) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if d := l.remainingLocked(key); d > 0 {
		return d
	}
	l.recordLocked(key, max, true)
	return 0
}

// failFlat mencatat satu kegagalan; mencapai max memasang kunci tetap 5 menit (tanpa eskalasi).
// Dipakai untuk kunci per IP agar dampaknya terbatas bagi pengguna sah di balik IP yang sama.
func (l *limiter) failFlat(key string, max int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.recordLocked(key, max, false)
}

func (l *limiter) recordLocked(key string, max int, escalate bool) {
	now := l.now()
	l.sweepLocked(now)
	e := l.m[key]
	if e == nil {
		if len(l.m) >= maxLimitKeys {
			return // penuh oleh entri terkunci; jangan tumbuh lagi
		}
		e = &entry{}
		l.m[key] = e
	}
	e.last = now
	e.count++
	if e.count < max {
		return
	}
	e.count = 0
	d := baseLockout
	if escalate {
		d = baseLockout << e.level
		if d > maxLockout || d <= 0 {
			d = maxLockout
		} else {
			e.level++
		}
	}
	e.until = now.Add(d)
}

func (l *limiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.m, key)
}

// clearUser menghapus semua kunci milik username (jalur pemulihan oleh Owner).
func (l *limiter) clearUser(username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k := range l.m {
		p := strings.Split(k, "|")
		if (len(p) == 3 && p[0] == "login" && p[1] == username) ||
			(len(p) == 3 && p[0] == "approve" && p[2] == username) ||
			(len(p) == 2 && p[0] == "pwd" && p[1] == username) {
			delete(l.m, k)
		}
	}
}

// clearIP menghapus kunci login sebuah IP (kunci IP dan kunci username+IP).
func (l *limiter) clearIP(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k := range l.m {
		p := strings.Split(k, "|")
		if (len(p) == 2 && p[0] == "loginip" && p[1] == ip) || (len(p) == 3 && p[0] == "login" && p[2] == ip) {
			delete(l.m, k)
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
