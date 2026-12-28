package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
)

const Version = "0.2.0"

// Config is the whole panel configuration. Zero is only the
// direct-download (free-upload) link builder now.
type Config struct {
	Listen    string `json:"listen"`
	AdminUser string `json:"admin_user"`
	PassSalt  string `json:"pass_salt"`
	PassHash  string `json:"pass_hash"`
	Secret    string `json:"secret"` // session signing

	// Legacy fields kept so old config files still load; unused.
	ControlPort int    `json:"control_port,omitempty"`
	DataDir     string `json:"data_dir,omitempty"`
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func pbkdf2(password, salt []byte, iter, keyLen int) []byte {
	hLen := 32
	numBlocks := (keyLen + hLen - 1) / hLen
	var dk []byte
	for block := 1; block <= numBlocks; block++ {
		mac := hmac.New(sha256.New, password)
		mac.Write(salt)
		mac.Write([]byte{byte(block >> 24), byte(block >> 16), byte(block >> 8), byte(block)})
		u := mac.Sum(nil)
		t := make([]byte, len(u))
		copy(t, u)
		for i := 1; i < iter; i++ {
			mac = hmac.New(sha256.New, password)
			mac.Write(u)
			u = mac.Sum(nil)
			for j := range t {
				t[j] ^= u[j]
			}
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}

// 6000 iterations on purpose: the panel runs on a 1-CPU server and
// 120k made login take ~14s.
func hashPassword(pw string) (salt, hash string) {
	s := make([]byte, 16)
	rand.Read(s)
	h := pbkdf2([]byte(pw), s, 6000, 32)
	return hex.EncodeToString(s), hex.EncodeToString(h)
}

func checkPassword(pw, saltHex, hashHex string) bool {
	s, err1 := hex.DecodeString(saltHex)
	want, err2 := hex.DecodeString(hashHex)
	if err1 != nil || err2 != nil {
		return false
	}
	got := pbkdf2([]byte(pw), s, 6000, 32)
	return hmac.Equal(got, want)
}

func loadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	if c.Listen == "" {
		c.Listen = "0.0.0.0:7788"
	}
	if c.AdminUser == "" {
		c.AdminUser = "admin"
	}
	return &c, nil
}

func saveConfig(path string, c *Config) error {
	b, _ := json.MarshalIndent(c, "", "  ")
	os.MkdirAll(filepath.Dir(path), 0700)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
