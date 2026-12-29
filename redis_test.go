package aetherupload

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

const testSavedPath = "storage/app/aetherupload/file/202608/a.bin"

func TestRedisSavedPathTTL(t *testing.T) {
	svc, _ := newSvc(t, nil)
	if svc.redisTTL() != 604800 {
		t.Fatalf("default ttl = %d", svc.redisTTL())
	}
	svc2, _ := newSvc(t, func(c *Config) { c.ResourceRedisExpire = 3600 })
	if svc2.redisTTL() != 3600 {
		t.Fatalf("override ttl = %d", svc2.redisTTL())
	}
}

func TestRedisSavedPathGetKey(t *testing.T) {
	key, err := RedisSavedPathGetKey("file", "abc123")
	if err != nil || key != "file_abc123" {
		t.Fatalf("key = %q err=%v", key, err)
	}
	if _, err := RedisSavedPathGetKey("file", "bad hash"); err == nil {
		t.Fatal("malformed hash must fail")
	}
}

func TestRedisSavedPathSetGetTTLAndLegacyFallback(t *testing.T) {
	mem := NewMemoryRedis()
	if err := RedisSavedPathSet(mem, "file_hash1", testSavedPath, 604800); err != nil {
		t.Fatal(err)
	}
	v, err := RedisSavedPathGet(mem, "file_hash1")
	if err != nil || v != testSavedPath {
		t.Fatalf("get = %q err=%v", v, err)
	}
	if ttl, ok := mem.TTL(RedisKeyPrefix + "file_hash1"); !ok || ttl != 604800 {
		t.Fatalf("ttl = %d ok=%v", ttl, ok)
	}
	if _, err := RedisSavedPathGet(mem, "missing"); err == nil || err.Error() != "read error" {
		t.Fatalf("missing err = %v", err)
	}

	// legacy hash fallback and precedence
	mem.SetHashField(LegacyRedisHashKey, "file_legacy", "file_202608_legacy.gif")
	if v, err := RedisSavedPathGet(mem, "file_legacy"); err != nil || v != "file_202608_legacy.gif" {
		t.Fatalf("legacy get = %q err=%v", v, err)
	}
	mem.SetHashField(LegacyRedisHashKey, "file_hash1", "legacy-path")
	if v, _ := RedisSavedPathGet(mem, "file_hash1"); v != testSavedPath {
		t.Fatalf("new key must win: %q", v)
	}
	ok, err := RedisSavedPathExists(mem, "file_hash1")
	if err != nil || !ok {
		t.Fatal("exists new")
	}
	ok, err = RedisSavedPathExists(mem, "file_legacy")
	if err != nil || !ok {
		t.Fatal("exists legacy")
	}
	ok, _ = RedisSavedPathExists(mem, "nope")
	if ok {
		t.Fatal("exists missing")
	}
}

func TestRedisSavedPathSetMultiAndDeleteAll(t *testing.T) {
	mem := NewMemoryRedis()
	entries := map[string]string{"file_h1": testSavedPath, "file_h2": "other"}
	if err := RedisSavedPathSetMulti(mem, entries, 7200); err != nil {
		t.Fatal(err)
	}
	for key, want := range entries {
		got, err := RedisSavedPathGet(mem, key)
		if err != nil || got != want {
			t.Fatalf("%s = %q err=%v", key, got, err)
		}
		if ttl, _ := mem.TTL(RedisKeyPrefix + key); ttl != 7200 {
			t.Fatalf("%s ttl=%d", key, ttl)
		}
	}
	mem.SetHashField(LegacyRedisHashKey, "file_h1", testSavedPath)
	_ = mem.SetEX("unrelated:key", 60, "keep-me")
	if err := RedisSavedPathDeleteAll(mem); err != nil {
		t.Fatal(err)
	}
	if ok, _ := RedisSavedPathExists(mem, "file_h1"); ok {
		t.Fatal("h1 must be gone")
	}
	if ok, _ := mem.Exists("unrelated:key"); !ok {
		t.Fatal("unrelated key must survive")
	}
}

func TestRedisSavedPathDelete(t *testing.T) {
	mem := NewMemoryRedis()
	_ = RedisSavedPathSet(mem, "file_h1", testSavedPath, 60)
	mem.SetHashField(LegacyRedisHashKey, "file_h1", testSavedPath)
	if err := RedisSavedPathDelete(mem, "file_h1"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := mem.Exists(RedisKeyPrefix + "file_h1"); ok {
		t.Fatal("string record remains")
	}
	if ok, _ := mem.HExists(LegacyRedisHashKey, "file_h1"); ok {
		t.Fatal("hash field remains")
	}
	if err := RedisSavedPathDelete(mem, "missing"); err != nil {
		t.Fatalf("delete must be idempotent: %v", err)
	}
}

func TestMemoryRedisExpiry(t *testing.T) {
	mem := NewMemoryRedis()
	if err := mem.SetEX("k", 1, "v"); err != nil {
		t.Fatal(err)
	}
	if v, ok, _ := mem.Get("k"); !ok || v != "v" {
		t.Fatal("value should be readable before expiry")
	}
	mem.mu.Lock()
	e := mem.strings["k"]
	e.expiresAt = time.Now().Add(-time.Second)
	mem.strings["k"] = e
	mem.mu.Unlock()
	if _, ok, _ := mem.Get("k"); ok {
		t.Fatal("expired value must not be readable")
	}
	if err := mem.SetEX("k", 0, "v"); err == nil {
		t.Fatal("ttl 0 must fail")
	}
}

func TestServiceDeleteResourceAndLinks(t *testing.T) {
	svc, mem := newSvc(t, func(c *Config) { c.InstantCompletion = true })
	ensureGroupDirs(t, svc)
	path := writeResourceFile(t, svc, testRootDir, testGroupDir, testSubDir, "abc.gif", []byte("GIF89a"))
	savedPath := "file_202608_abc.gif"
	_ = RedisSavedPathSet(mem, "file_abc", savedPath, 604800)

	res, ok := svc.GetResource(savedPath)
	if !ok || res.Name != "abc.gif" {
		t.Fatalf("GetResource = %#v ok=%v", res, ok)
	}
	if _, ok := svc.GetResource("garbage"); ok {
		t.Fatal("bad path should not resolve")
	}
	if !svc.DeleteResource(savedPath) {
		t.Fatal("DeleteResource failed")
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("file must be deleted")
	}
	if ok, _ := RedisSavedPathExists(mem, "file_abc"); ok {
		t.Fatal("redis record must be deleted")
	}
	// idempotent when file already gone
	if !svc.DeleteResource(savedPath) {
		t.Fatal("DeleteResource must be idempotent")
	}
	if svc.DisplayLink(savedPath) != "/aetherupload/display/file_202608_abc.gif" {
		t.Fatal("DisplayLink")
	}
	if svc.DownloadLink(savedPath, "new") != "/aetherupload/download/file_202608_abc.gif/new" {
		t.Fatal("DownloadLink")
	}
}

func TestRedisClientRESP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	commands := make(chan string, 64)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					args, err := readRESP(r)
					if err != nil {
						return
					}
					var parts []string
					if arr, ok := args.([]any); ok {
						for _, a := range arr {
							parts = append(parts, fmt.Sprint(a))
						}
					}
					cmd := strings.Join(parts, " ")
					commands <- cmd
					switch {
					case strings.HasPrefix(cmd, "SETEX "):
						_, _ = c.Write([]byte("+OK\r\n"))
					case strings.HasPrefix(cmd, "GET nil"):
						_, _ = c.Write([]byte("$-1\r\n"))
					case strings.HasPrefix(cmd, "GET "):
						_, _ = c.Write([]byte("$11\r\nfile_path.x\r\n"))
					case strings.HasPrefix(cmd, "EXISTS "):
						_, _ = c.Write([]byte(":1\r\n"))
					case strings.HasPrefix(cmd, "KEYS "):
						_, _ = c.Write([]byte("*2\r\n$3\r\nk:1\r\n$3\r\nk:2\r\n"))
					case strings.HasPrefix(cmd, "HGET "):
						_, _ = c.Write([]byte("$-1\r\n"))
					case strings.HasPrefix(cmd, "HEXISTS "):
						_, _ = c.Write([]byte(":0\r\n"))
					case strings.HasPrefix(cmd, "DEL "), strings.HasPrefix(cmd, "HDEL "):
						_, _ = c.Write([]byte(":1\r\n"))
					default:
						_, _ = c.Write([]byte("-ERR unknown\r\n"))
					}
				}
			}(conn)
		}
	}()

	client := NewRedisClient(ln.Addr().String(), "", 0)
	if err := client.SetEX("k", 60, "v"); err != nil {
		t.Fatalf("SetEX: %v", err)
	}
	v, ok, err := client.Get("k")
	if err != nil || !ok || v != "file_path.x" {
		t.Fatalf("Get = %q ok=%v err=%v", v, ok, err)
	}
	if _, ok, _ := client.Get("nil"); ok {
		t.Fatal("nil reply should be not found")
	}
	if ok, _ := client.Exists("k"); !ok {
		t.Fatal("Exists")
	}
	keys, err := client.Keys("aetherupload:resource:*")
	if err != nil || len(keys) != 2 {
		t.Fatalf("Keys = %v err=%v", keys, err)
	}
	if _, ok, _ := client.HGet("h", "f"); ok {
		t.Fatal("HGet nil")
	}
	if ok, _ := client.HExists("h", "f"); ok {
		t.Fatal("HExists")
	}
	if err := client.Del("k"); err != nil {
		t.Fatal(err)
	}
	if err := client.HDel("h", "f"); err != nil {
		t.Fatal(err)
	}
	select {
	case cmd := <-commands:
		if !strings.HasPrefix(cmd, "SETEX k 60 v") {
			t.Fatalf("first command = %q", cmd)
		}
	default:
		t.Fatal("expected a recorded command")
	}

	// server-side error reply is surfaced
	if _, err := client.Do("BOGUS"); err == nil || !strings.Contains(err.Error(), "ERR unknown") {
		t.Fatalf("error reply = %v", err)
	}
}

func TestRedisClientAuthAndSelect(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan []string, 3)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		for i := 0; i < 3; i++ {
			args, err := readRESP(r)
			if err != nil {
				return
			}
			var parts []string
			arr, _ := args.([]any)
			for _, a := range arr {
				parts = append(parts, fmt.Sprint(a))
			}
			got <- parts
			if i < 2 {
				_, _ = conn.Write([]byte("+OK\r\n"))
			} else {
				_, _ = conn.Write([]byte("$2\r\nhi\r\n"))
			}
		}
	}()
	client := NewRedisClient(ln.Addr().String(), "secret", 2)
	v, ok, err := client.Get("k")
	if err != nil || !ok || v != "hi" {
		t.Fatalf("Get = %q ok=%v err=%v", v, ok, err)
	}
	close(got)
	var cmds [][]string
	for c := range got {
		cmds = append(cmds, c)
	}
	if len(cmds) != 3 || cmds[0][0] != "AUTH" || cmds[1][0] != "SELECT" || cmds[2][0] != "GET" {
		t.Fatalf("commands = %v", cmds)
	}
}
