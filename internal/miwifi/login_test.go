package miwifi

import "testing"

func TestBuildNonce(t *testing.T) {
	got := BuildNonce("aa:bb:cc:dd:ee:ff", 1700000000, 1234)
	want := "0_aa:bb:cc:dd:ee:ff_1700000000_1234"
	if got != want {
		t.Fatalf("BuildNonce = %q, want %q", got, want)
	}
}

// 用著名 SHA1 向量锁定 hex 编码格式:sha1("abc") = a9993e36...
func TestHashAlgoSHA1Anchor(t *testing.T) {
	got := sha1hex("abc")
	want := "a9993e364706816aba3e25717850c26c9cd0d89d"
	if got != want {
		t.Fatalf("sha1hex(abc) = %q, want %q", got, want)
	}
}

// 验证两段哈希的组合顺序:外层(nonce + 内层(plain+key))
func TestHashPasswordComposition(t *testing.T) {
	plain, key, nonce := "secret", "thekey", "0_mac_1_2"
	inner := sha1hex(plain + key)
	want := sha1hex(nonce + inner)
	got := HashPassword(plain, key, nonce, SHA1)
	if got != want {
		t.Fatalf("HashPassword = %q, want %q", got, want)
	}
	if len(got) != 40 {
		t.Fatalf("SHA1 hex 长度应为 40, 实际 %d", len(got))
	}
}

func TestHashPasswordSHA256Length(t *testing.T) {
	got := HashPassword("secret", "thekey", "0_mac_1_2", SHA256)
	if len(got) != 64 {
		t.Fatalf("SHA256 hex 长度应为 64, 实际 %d", len(got))
	}
}
