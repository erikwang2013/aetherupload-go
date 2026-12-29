package aetherupload

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func respParts(args any) []string {
	arr, _ := args.([]any)
	parts := make([]string, 0, len(arr))
	for _, a := range arr {
		parts = append(parts, fmt.Sprint(a))
	}
	return parts
}

func TestRedisClientReusesConnection(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var accepts int32
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			atomic.AddInt32(&accepts, 1)
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					if _, err := readRESP(r); err != nil {
						return
					}
					_, _ = c.Write([]byte("+OK\r\n"))
				}
			}(conn)
		}
	}()

	client := NewRedisClient(ln.Addr().String(), "", 0)
	defer client.Close()
	for i := 0; i < 5; i++ {
		if err := client.SetEX("k", 60, "v"); err != nil {
			t.Fatalf("SetEX #%d: %v", i, err)
		}
	}
	if got := atomic.LoadInt32(&accepts); got != 1 {
		t.Fatalf("accepted %d connections, want 1 (connection should be reused)", got)
	}
}

func TestRedisClientErrorReplyKeepsConnection(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var accepts int32
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			atomic.AddInt32(&accepts, 1)
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				first := true
				for {
					if _, err := readRESP(r); err != nil {
						return
					}
					if first {
						first = false
						_, _ = c.Write([]byte("-ERR bad command\r\n"))
					} else {
						_, _ = c.Write([]byte("+OK\r\n"))
					}
				}
			}(conn)
		}
	}()

	client := NewRedisClient(ln.Addr().String(), "", 0)
	defer client.Close()
	if _, err := client.Do("BAD"); err == nil || !strings.Contains(err.Error(), "ERR bad command") {
		t.Fatalf("error reply = %v", err)
	}
	if err := client.SetEX("k", 60, "v"); err != nil {
		t.Fatalf("next command failed: %v", err)
	}
	if got := atomic.LoadInt32(&accepts); got != 1 {
		t.Fatalf("error reply caused reconnect: accepts=%d", got)
	}
}

func TestRedisClientReconnectsAfterBrokenConnection(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var accepts int32
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			atomic.AddInt32(&accepts, 1)
			go func(c net.Conn) {
				r := bufio.NewReader(c)
				if _, err := readRESP(r); err != nil {
					c.Close()
					return
				}
				_, _ = c.Write([]byte("+OK\r\n"))
				c.Close()
			}(conn)
		}
	}()

	client := NewRedisClient(ln.Addr().String(), "", 0)
	defer client.Close()
	if err := client.SetEX("k", 60, "v"); err != nil {
		t.Fatalf("first command: %v", err)
	}
	if err := client.SetEX("k", 60, "v"); err != nil {
		t.Fatalf("second command should reconnect transparently: %v", err)
	}
	if got := atomic.LoadInt32(&accepts); got < 2 {
		t.Fatalf("expected a reconnect, accepts=%d", got)
	}
}

func TestRedisClientClose(t *testing.T) {
	client := NewRedisClient("127.0.0.1:1", "", 0)
	if err := client.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := client.Do("GET", "k"); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("Do after Close = %v", err)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestRedisClientScanEach(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cmds := make(chan string, 4)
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
					parts := respParts(args)
					cmds <- strings.Join(parts, " ")
					if len(parts) > 1 && parts[1] == "0" {
						_, _ = c.Write([]byte("*2\r\n$1\r\n1\r\n*2\r\n$3\r\na:1\r\n$3\r\na:2\r\n"))
					} else {
						_, _ = c.Write([]byte("*2\r\n$1\r\n0\r\n*1\r\n$3\r\na:3\r\n"))
					}
				}
			}(conn)
		}
	}()

	client := NewRedisClient(ln.Addr().String(), "", 0)
	defer client.Close()
	var batches [][]string
	err = client.ScanEach("a:*", 2, func(keys []string) error {
		batches = append(batches, append([]string(nil), keys...))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(batches) != 2 || len(batches[0]) != 2 || len(batches[1]) != 1 || batches[1][0] != "a:3" {
		t.Fatalf("batches = %v", batches)
	}
	close(cmds)
	var got []string
	for c := range cmds {
		got = append(got, c)
	}
	if len(got) != 2 || got[0] != "SCAN 0 MATCH a:* COUNT 2" || got[1] != "SCAN 1 MATCH a:* COUNT 2" {
		t.Fatalf("commands = %v", got)
	}
}

type scanOnlyRedis struct {
	batches    [][]string
	delCalls   [][]string
	keysCalled bool
}

func (r *scanOnlyRedis) Get(string) (string, bool, error) { return "", false, nil }
func (r *scanOnlyRedis) SetEX(string, int, string) error  { return nil }
func (r *scanOnlyRedis) Exists(string) (bool, error)      { return false, nil }
func (r *scanOnlyRedis) Keys(string) ([]string, error) {
	r.keysCalled = true
	return nil, errors.New("Keys must not be called")
}
func (r *scanOnlyRedis) HGet(string, string) (string, bool, error) { return "", false, nil }
func (r *scanOnlyRedis) HExists(string, string) (bool, error)      { return false, nil }
func (r *scanOnlyRedis) HDel(string, ...string) error              { return nil }
func (r *scanOnlyRedis) Del(keys ...string) error {
	r.delCalls = append(r.delCalls, append([]string(nil), keys...))
	return nil
}
func (r *scanOnlyRedis) ScanEach(match string, count int, fn func([]string) error) error {
	for _, b := range r.batches {
		if err := fn(b); err != nil {
			return err
		}
	}
	return nil
}

func TestRedisSavedPathDeleteAllUsesScanner(t *testing.T) {
	r := &scanOnlyRedis{batches: [][]string{
		{RedisKeyPrefix + "a", RedisKeyPrefix + "b"},
		{RedisKeyPrefix + "c"},
	}}
	if err := RedisSavedPathDeleteAll(r); err != nil {
		t.Fatal(err)
	}
	if r.keysCalled {
		t.Fatal("Keys must not be used when RedisScanner is implemented")
	}
	if len(r.delCalls) != 3 {
		t.Fatalf("del calls = %v", r.delCalls)
	}
	if len(r.delCalls[0]) != 1 || r.delCalls[0][0] != LegacyRedisHashKey {
		t.Fatalf("legacy hash delete = %v", r.delCalls[0])
	}
	if len(r.delCalls[1]) != 2 || len(r.delCalls[2]) != 1 {
		t.Fatalf("batch deletes = %v", r.delCalls[1:])
	}
}

func TestMemoryRedisScanEachBatches(t *testing.T) {
	mem := NewMemoryRedis()
	for i := 1; i <= 5; i++ {
		if err := RedisSavedPathSet(mem, fmt.Sprintf("file_h%d", i), "path", 60); err != nil {
			t.Fatal(err)
		}
	}
	_ = mem.SetEX("unrelated", 60, "keep")
	var sizes []int
	var all []string
	if err := mem.ScanEach(RedisKeyPrefix+"*", 2, func(keys []string) error {
		sizes = append(sizes, len(keys))
		all = append(all, keys...)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(sizes) != 3 || sizes[0] != 2 || sizes[1] != 2 || sizes[2] != 1 {
		t.Fatalf("batch sizes = %v", sizes)
	}
	if len(all) != 5 {
		t.Fatalf("keys = %v", all)
	}
	for _, k := range all {
		if !strings.HasPrefix(k, RedisKeyPrefix) {
			t.Fatalf("unexpected key %q", k)
		}
	}
}

func TestMemoryRedisSweepsExpiredKeys(t *testing.T) {
	mem := NewMemoryRedis()
	if err := mem.SetEX("expired", 60, "v"); err != nil {
		t.Fatal(err)
	}
	if err := mem.SetEX("live", 60, "v"); err != nil {
		t.Fatal(err)
	}
	mem.mu.Lock()
	e := mem.strings["expired"]
	e.expiresAt = time.Now().Add(-time.Second)
	mem.strings["expired"] = e
	mem.mu.Unlock()

	for i := 0; i < memoryRedisSweepEvery; i++ {
		if err := mem.SetEX(fmt.Sprintf("k%d", i), 60, "v"); err != nil {
			t.Fatal(err)
		}
	}
	mem.mu.Lock()
	_, expiredStillThere := mem.strings["expired"]
	_, liveStillThere := mem.strings["live"]
	mem.mu.Unlock()
	if expiredStillThere {
		t.Fatal("expired key was not swept")
	}
	if !liveStillThere {
		t.Fatal("live key was removed")
	}
}
