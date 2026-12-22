package api

import "testing"

func TestValidSenderID(t *testing.T) {
	ok := []string{"aabbccddeeff", "ARB20A103215", "192.168.1.1", "sender_1:2-3", "a"}
	bad := []string{"", "bad sender", "a/b", "名称", "x@y", string(make([]byte, 65))}
	for _, s := range ok {
		if !validSenderID(s) {
			t.Fatalf("应通过: %q", s)
		}
	}
	for _, s := range bad {
		if validSenderID(s) {
			t.Fatalf("应拒绝: %q", s)
		}
	}
}
