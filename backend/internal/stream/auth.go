package stream

import (
	"crypto/hmac"
	"crypto/sha256"
)

const (
	ChallengeSize = 16     // E1 送的隨機數
	AuthSize      = 32 + 8 // Voxa 回的 HMAC-SHA256 + resumeFrom
	authLabel     = "e1voxa-auth"
)

// AuthMAC = HMAC-SHA256(key, "e1voxa-auth" ‖ nonce)（設計 §8.1）。
func AuthMAC(key, nonce []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(authLabel))
	m.Write(nonce)
	return m.Sum(nil)
}

func VerifyAuth(key, nonce, mac []byte) bool { return hmac.Equal(AuthMAC(key, nonce), mac) }
