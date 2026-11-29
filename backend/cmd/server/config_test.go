package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocalJWTSecretConcurrentStart(t *testing.T) {
	name := filepath.Join(t.TempDir(), "new", ".jwt_secret")
	const n = 12
	keys := make(chan string, n)
	errs := make(chan error, n)
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		go func() { <-start; key, err := readOrCreateJWTSecret(name); keys <- key; errs <- err }()
	}
	close(start)
	all := map[string]bool{}
	for i := 0; i < n; i++ {
		all[<-keys] = true
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(name)
	if len(all) != 1 || all[""] || err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("同时启动的进程必须复用一个已持久化的私有密钥")
	}
	if err := os.WriteFile(name, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readOrCreateJWTSecret(name); err == nil {
		t.Fatal("损坏的文件不应导致静默轮换")
	}
}
