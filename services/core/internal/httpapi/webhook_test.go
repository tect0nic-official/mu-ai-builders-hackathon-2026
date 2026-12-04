package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func sign(secret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

func TestVerifyGithubSignature(t *testing.T) {
	body := []byte(`{"a":1}`)
	good := sign("s3cret", body)
	cases := []struct {
		name, secret, hdr string
		want              bool
	}{
		{"valid", "s3cret", good, true},
		{"wrong secret", "other", good, false},
		{"empty secret", "", good, false},
		{"missing header", "s3cret", "", false},
		{"no prefix", "s3cret", good[len("sha256="):], false},
		{"bad hex", "s3cret", "sha256=zz", false},
		{"tampered", "s3cret", sign("s3cret", []byte("x")), false},
	}
	for _, c := range cases {
		if got := verifyGithubSignature(c.secret, body, c.hdr); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}
