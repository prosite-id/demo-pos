package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
)

const hashPrefix = "pbkdf2-sha256"

// 600.000 iterasi sesuai rekomendasi OWASP untuk PBKDF2-HMAC-SHA256. var agar test bisa menurunkannya.
// Hash menyimpan jumlah iterasinya sendiri; hash lama di-hash ulang saat login (lihat needsRehash).
// Implementasi sendiri dipakai karena crypto/pbkdf2 baru ada di Go 1.24 sedangkan go.mod menargetkan 1.22.
var pbkdf2Iterations = 600000

// needsRehash melaporkan apakah hash memakai iterasi lebih sedikit dari standar saat ini.
func needsRehash(encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != hashPrefix {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	return err == nil && iter < pbkdf2Iterations
}

// pbkdf2 menghitung satu blok (32 byte) PBKDF2-HMAC-SHA256 (RFC 8018).
func pbkdf2(password, salt []byte, iter int) []byte {
	prf := hmac.New(sha256.New, password)
	prf.Write(salt)
	prf.Write([]byte{0, 0, 0, 1})
	u := prf.Sum(nil)
	out := append([]byte(nil), u...)
	for i := 1; i < iter; i++ {
		prf.Reset()
		prf.Write(u)
		u = prf.Sum(u[:0])
		for j := range out {
			out[j] ^= u[j]
		}
	}
	return out
}

// hashSecret menghasilkan hash berformat "pbkdf2-sha256$iter$salt$hash" untuk kata sandi atau PIN.
func hashSecret(secret string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	sum := pbkdf2([]byte(secret), salt, pbkdf2Iterations)
	enc := base64.RawStdEncoding
	return fmt.Sprintf("%s$%d$%s$%s", hashPrefix, pbkdf2Iterations, enc.EncodeToString(salt), enc.EncodeToString(sum)), nil
}

// checkSecret membandingkan secret dengan hash dalam waktu konstan.
func checkSecret(secret, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != hashPrefix {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 1 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(pbkdf2([]byte(secret), salt, iter), want) == 1
}
