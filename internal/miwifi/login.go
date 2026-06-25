package miwifi

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
)

// HashAlgo 选择密码哈希算法。初代小米万兆路由器实际用哪种需真机确认,
// 默认 SHA1(多数 MiWiFi 固件),必要时切 SHA256。
type HashAlgo int

const (
	SHA1 HashAlgo = iota
	SHA256
)

func sha1hex(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func sha256hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func hashOf(s string, algo HashAlgo) string {
	if algo == SHA256 {
		return sha256hex(s)
	}
	return sha1hex(s)
}

// BuildNonce 构造 MiWiFi 登录 nonce: type_deviceId_time_random,type 固定 0。
func BuildNonce(mac string, ts int64, rnd int) string {
	return "0_" + mac + "_" + strconv.FormatInt(ts, 10) + "_" + strconv.Itoa(rnd)
}

// HashPassword 计算 MiWiFi 登录密码: algo(nonce + algo(plain + key))。
func HashPassword(plain, key, nonce string, algo HashAlgo) string {
	inner := hashOf(plain+key, algo)
	return hashOf(nonce+inner, algo)
}
