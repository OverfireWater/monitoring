package crypto_test

import (
	"bytes"
	"encoding/base64"
	"testing"

	"monitoring/backend/internal/crypto"
)

func testKey(t *testing.T) []byte {
	t.Helper()
	key, err := crypto.ParseKey(base64.RawStdEncoding.EncodeToString(bytes.Repeat([]byte{0x5a}, 32)))
	if err != nil {
		t.Fatalf("ParseKey 应通过: %v", err)
	}
	return key
}

// 往返：输出布局为 nonce || 密文 || tag，空串与中文口令都能原样还原。
func TestEncryptDecryptGCMRoundTrip(t *testing.T) {
	key := testKey(t)
	for _, plain := range []string{"", "p@ssw0rd", "含中文的设备口令"} {
		blob, err := crypto.EncryptGCM(key, plain)
		if err != nil {
			t.Fatalf("EncryptGCM(%q) 失败: %v", plain, err)
		}
		if want := crypto.GCMNonceSize + len(plain) + crypto.GCMTagSize; len(blob) != want {
			t.Fatalf("密文长度=%d，应 %d", len(blob), want)
		}
		got, err := crypto.DecryptGCM(key, blob)
		if err != nil || got != plain {
			t.Fatalf("DecryptGCM 往返不符: got=%q err=%v", got, err)
		}
	}
}

// 每次加密的 nonce 都不同，同一明文不会得到相同密文。
func TestEncryptGCMNonceIsRandom(t *testing.T) {
	key := testKey(t)
	a, err := crypto.EncryptGCM(key, "same")
	if err != nil {
		t.Fatalf("EncryptGCM 失败: %v", err)
	}
	b, err := crypto.EncryptGCM(key, "same")
	if err != nil {
		t.Fatalf("EncryptGCM 失败: %v", err)
	}
	if bytes.Equal(a, b) {
		t.Fatal("两次加密结果相同：nonce 未随机化")
	}
}

// 换一把 key 必须解密失败（GCM 认证失败），且错误不泄露密钥。
func TestDecryptGCMWrongKey(t *testing.T) {
	key := testKey(t)
	other := bytes.Repeat([]byte{0x11}, crypto.EncKeySize)
	blob, err := crypto.EncryptGCM(key, "secret")
	if err != nil {
		t.Fatalf("EncryptGCM 失败: %v", err)
	}
	if _, err := crypto.DecryptGCM(other, blob); err == nil {
		t.Fatal("错误 key 不应解密成功")
	}
}

// 密文任意 1 字节被篡改（nonce / 密文 / tag）都必须解密失败。
func TestDecryptGCMTampered(t *testing.T) {
	key := testKey(t)
	blob, err := crypto.EncryptGCM(key, "secret")
	if err != nil {
		t.Fatalf("EncryptGCM 失败: %v", err)
	}
	for i := 0; i < len(blob); i++ {
		tampered := append([]byte{}, blob...)
		tampered[i] ^= 0x01
		if _, err := crypto.DecryptGCM(key, tampered); err == nil {
			t.Fatalf("篡改第 %d 字节后不应解密成功", i)
		}
	}
}

// 长度不足 12+16 字节直接拒绝，不做部分解密。
func TestDecryptGCMTooShort(t *testing.T) {
	key := testKey(t)
	for _, n := range []int{0, 1, crypto.GCMNonceSize, crypto.GCMNonceSize + crypto.GCMTagSize - 1} {
		if _, err := crypto.DecryptGCM(key, make([]byte, n)); err == nil {
			t.Fatalf("%d 字节密文不应解密成功", n)
		}
	}
}

// 密钥长度不是 32 字节：加解密都返回错误。
func TestGCMBadKeyLength(t *testing.T) {
	for _, n := range []int{0, 16, 31, 33} {
		key := make([]byte, n)
		if _, err := crypto.EncryptGCM(key, "x"); err == nil {
			t.Fatalf("%d 字节 key 不应加密成功", n)
		}
		if _, err := crypto.DecryptGCM(key, make([]byte, crypto.GCMNonceSize+crypto.GCMTagSize)); err == nil {
			t.Fatalf("%d 字节 key 不应解密成功", n)
		}
	}
}

// ParseKey：标准与无填充 base64 均可，空串、非 base64、长度非 32 字节必须报错。
func TestParseKey(t *testing.T) {
	key := bytes.Repeat([]byte{0x42}, 32)
	cases := []struct {
		name string
		in   string
		ok   bool
	}{
		{"标准 base64", base64.StdEncoding.EncodeToString(key), true},
		{"无填充 base64", base64.RawStdEncoding.EncodeToString(key), true},
		{"前后空白", "  " + base64.StdEncoding.EncodeToString(key) + "\n", true},
		{"空串", "", false},
		{"非 base64", "!!!not-base64!!!", false},
		{"长度不足", base64.StdEncoding.EncodeToString(make([]byte, 16)), false},
		{"长度超限", base64.StdEncoding.EncodeToString(make([]byte, 33)), false},
	}
	for _, c := range cases {
		got, err := crypto.ParseKey(c.in)
		if c.ok {
			if err != nil || len(got) != crypto.EncKeySize {
				t.Fatalf("%s：应解析出 32 字节，got=%d err=%v", c.name, len(got), err)
			}
			continue
		}
		if err == nil {
			t.Fatalf("%s：应返回错误", c.name)
		}
	}
}
