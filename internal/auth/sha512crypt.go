package auth

import (
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	sha512CryptDefaultRounds = 5000
	sha512CryptMinRounds     = 1000
	sha512CryptMaxRounds     = 999999999
	cryptBase64Alphabet      = "./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
)

// HashSHA512Crypt hashes password using glibc-compatible $6$ SHA-512 crypt in pure Go.
func HashSHA512Crypt(password string) (string, error) {
	rawSalt := make([]byte, 12)
	if _, err := rand.Read(rawSalt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	salt := make([]byte, 16)
	for i := range salt {
		b := rawSalt[i%len(rawSalt)] ^ byte(i*17)
		if i >= len(rawSalt) {
			b = rawSalt[i-len(rawSalt)] >> 2
		}
		salt[i] = cryptBase64Alphabet[int(b)%len(cryptBase64Alphabet)]
	}
	return sha512Crypt([]byte(password), salt, sha512CryptDefaultRounds, false), nil
}

// VerifySHA512Crypt checks password against a $6$[rounds=N$]<salt>$<hash> string in constant time.
func VerifySHA512Crypt(password, encoded string) bool {
	if !strings.HasPrefix(encoded, "$6$") {
		return false
	}
	rest := encoded[3:]
	rounds := sha512CryptDefaultRounds
	explicitRounds := false

	if strings.HasPrefix(rest, "rounds=") {
		idx := strings.IndexByte(rest, '$')
		if idx < 0 {
			return false
		}
		n, err := strconv.Atoi(rest[len("rounds="):idx])
		if err != nil || n <= 0 {
			return false
		}
		if n < sha512CryptMinRounds {
			n = sha512CryptMinRounds
		} else if n > sha512CryptMaxRounds {
			n = sha512CryptMaxRounds
		}
		rounds = n
		explicitRounds = true
		rest = rest[idx+1:]
	}

	idx := strings.IndexByte(rest, '$')
	if idx < 0 {
		return false
	}
	salt := rest[:idx]
	if len(salt) > 16 {
		salt = salt[:16]
	}

	computed := sha512Crypt([]byte(password), []byte(salt), rounds, explicitRounds)
	return subtle.ConstantTimeCompare([]byte(computed), []byte(encoded)) == 1
}

// sha512Crypt implements Ulrich Drepper's SHA-crypt ($6$) specification (pure Go, zero CGO).
func sha512Crypt(key, salt []byte, rounds int, explicitRounds bool) string {
	if len(salt) > 16 {
		salt = salt[:16]
	}
	keyLen := len(key)
	saltLen := len(salt)

	bCtx := sha512.New()
	bCtx.Write(key)
	bCtx.Write(salt)
	bCtx.Write(key)
	bSum := bCtx.Sum(nil)

	aCtx := sha512.New()
	aCtx.Write(key)
	aCtx.Write(salt)
	for cnt := keyLen; cnt > 64; cnt -= 64 {
		aCtx.Write(bSum)
	}
	if rem := keyLen % 64; rem > 0 {
		aCtx.Write(bSum[:rem])
	} else if keyLen > 0 {
		aCtx.Write(bSum)
	}
	for cnt := keyLen; cnt > 0; cnt >>= 1 {
		if (cnt & 1) != 0 {
			aCtx.Write(bSum)
		} else {
			aCtx.Write(key)
		}
	}
	aSum := aCtx.Sum(nil)

	dpCtx := sha512.New()
	for i := 0; i < keyLen; i++ {
		dpCtx.Write(key)
	}
	dpSum := dpCtx.Sum(nil)
	pBytes := repeatDigestBytes(dpSum, keyLen)

	dsCtx := sha512.New()
	for i := 0; i < 16+int(aSum[0]); i++ {
		dsCtx.Write(salt)
	}
	dsSum := dsCtx.Sum(nil)
	sBytes := repeatDigestBytes(dsSum, saltLen)

	cSum := aSum
	cCtx := sha512.New()
	for i := 0; i < rounds; i++ {
		cCtx.Reset()
		if (i & 1) != 0 {
			cCtx.Write(pBytes)
		} else {
			cCtx.Write(cSum)
		}
		if i%3 != 0 {
			cCtx.Write(sBytes)
		}
		if i%7 != 0 {
			cCtx.Write(pBytes)
		}
		if (i & 1) != 0 {
			cCtx.Write(cSum)
		} else {
			cCtx.Write(pBytes)
		}
		cSum = cCtx.Sum(nil)
	}

	var b strings.Builder
	b.WriteString("$6$")
	if explicitRounds {
		b.WriteString("rounds=")
		b.WriteString(strconv.Itoa(rounds))
		b.WriteByte('$')
	}
	b.Write(salt)
	b.WriteByte('$')

	b64From24Bit(&b, cSum[0], cSum[21], cSum[42], 4)
	b64From24Bit(&b, cSum[22], cSum[43], cSum[1], 4)
	b64From24Bit(&b, cSum[44], cSum[2], cSum[23], 4)
	b64From24Bit(&b, cSum[3], cSum[24], cSum[45], 4)
	b64From24Bit(&b, cSum[25], cSum[46], cSum[4], 4)
	b64From24Bit(&b, cSum[47], cSum[5], cSum[26], 4)
	b64From24Bit(&b, cSum[6], cSum[27], cSum[48], 4)
	b64From24Bit(&b, cSum[28], cSum[49], cSum[7], 4)
	b64From24Bit(&b, cSum[50], cSum[8], cSum[29], 4)
	b64From24Bit(&b, cSum[9], cSum[30], cSum[51], 4)
	b64From24Bit(&b, cSum[31], cSum[52], cSum[10], 4)
	b64From24Bit(&b, cSum[53], cSum[11], cSum[32], 4)
	b64From24Bit(&b, cSum[12], cSum[33], cSum[54], 4)
	b64From24Bit(&b, cSum[34], cSum[55], cSum[13], 4)
	b64From24Bit(&b, cSum[56], cSum[14], cSum[35], 4)
	b64From24Bit(&b, cSum[15], cSum[36], cSum[57], 4)
	b64From24Bit(&b, cSum[37], cSum[58], cSum[16], 4)
	b64From24Bit(&b, cSum[59], cSum[17], cSum[38], 4)
	b64From24Bit(&b, cSum[18], cSum[39], cSum[60], 4)
	b64From24Bit(&b, cSum[40], cSum[61], cSum[19], 4)
	b64From24Bit(&b, cSum[62], cSum[20], cSum[41], 4)
	b64From24Bit(&b, 0, 0, cSum[63], 2)

	return b.String()
}

func repeatDigestBytes(digest []byte, totalLen int) []byte {
	out := make([]byte, 0, totalLen)
	for rem := totalLen; rem > 0; {
		chunk := len(digest)
		if rem < chunk {
			chunk = rem
		}
		out = append(out, digest[:chunk]...)
		rem -= chunk
	}
	return out
}

func b64From24Bit(b *strings.Builder, b2, b1, b0 byte, n int) {
	w := uint32(b2)<<16 | uint32(b1)<<8 | uint32(b0)
	for i := 0; i < n; i++ {
		b.WriteByte(cryptBase64Alphabet[w&0x3f])
		w >>= 6
	}
}

// ErrAuthenticationFailed is returned on any invalid credential, ticket, CSRF token, or API token.
var ErrAuthenticationFailed = errors.New("authentication failure")
