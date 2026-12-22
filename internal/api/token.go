package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type claims struct {
	Sub  string `json:"sub"`
	Role string `json:"role"`
	Exp  int64  `json:"exp"`
}

func signToken(secret, user, role string, ttl time.Duration) (string, time.Time, error) {
	exp := time.Now().UTC().Add(ttl)
	payload, err := json.Marshal(claims{Sub: user, Role: role, Exp: exp.Unix()})
	if err != nil {
		return "", exp, err
	}
	p := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(p))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return p + "." + sig, exp, nil
}

func verifyToken(secret, token string) (claims, error) {
	var c claims
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return c, errors.New("token 格式错误")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(parts[0]))
	want := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(want), []byte(parts[1])) {
		return c, errors.New("token 签名错误")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(payload, &c); err != nil {
		return c, err
	}
	if time.Now().Unix() >= c.Exp {
		return c, fmt.Errorf("token 已过期")
	}
	if c.Sub == "" {
		return c, errors.New("token 缺少用户")
	}
	return c, nil
}

func encodeCursor(ts time.Time, id int64) string {
	if id == 0 || ts.IsZero() {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d:%d", ts.UnixNano(), id)))
}

func decodeCursor(s string) (time.Time, int64, error) {
	if s == "" {
		return time.Time{}, 0, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, 0, fmt.Errorf("cursor 非法")
	}
	var sec, id int64
	if _, err := fmt.Sscanf(string(raw), "%d:%d", &sec, &id); err != nil {
		return time.Time{}, 0, fmt.Errorf("cursor 非法")
	}
	if id <= 0 || sec <= 0 {
		return time.Time{}, 0, nil
	}
	return time.Unix(0, sec).UTC(), id, nil
}
