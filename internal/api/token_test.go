package api

import (
	"strings"
	"testing"
	"time"
)

func TestTokenRoundTrip(t *testing.T) {
	tok, exp, err := signToken("secret", "admin", "admin", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !exp.After(time.Now()) {
		t.Fatal("过期时间不对")
	}
	c, err := verifyToken("secret", tok)
	if err != nil {
		t.Fatal(err)
	}
	if c.Sub != "admin" || c.Role != "admin" {
		t.Fatalf("claims=%+v", c)
	}
}

func TestTokenTampered(t *testing.T) {
	tok, _, _ := signToken("secret", "admin", "admin", time.Hour)
	parts := strings.Split(tok, ".")
	bad := parts[0] + "." + strings.Repeat("A", len(parts[1]))
	if _, err := verifyToken("secret", bad); err == nil {
		t.Fatal("篡改签名应失败")
	}
	if _, err := verifyToken("other", tok); err == nil {
		t.Fatal("换密钥应失败")
	}
}

func TestTokenExpired(t *testing.T) {
	tok, _, _ := signToken("secret", "admin", "admin", -time.Second)
	if _, err := verifyToken("secret", tok); err == nil {
		t.Fatal("过期 token 应失败")
	}
}

func TestCursorRoundTrip(t *testing.T) {
	ts := time.Unix(1796682553, 0).UTC()
	c := encodeCursor(ts, 42)
	gotTS, gotID, err := decodeCursor(c)
	if err != nil {
		t.Fatal(err)
	}
	if !gotTS.Equal(ts) || gotID != 42 {
		t.Fatalf("got %v %d", gotTS, gotID)
	}
	if _, _, err := decodeCursor("not-base64!!"); err == nil {
		t.Fatal("非法 cursor 应报错")
	}
}
