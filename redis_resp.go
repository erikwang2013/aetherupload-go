package aetherupload

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RedisClient is a minimal RESP2 client implementing the Redis port. It
// reuses one connection (commands are serialized by a mutex) and
// transparently reconnects once when the connection breaks.
type RedisClient struct {
	Addr     string
	Password string
	DB       int
	Timeout  time.Duration

	mu     sync.Mutex
	conn   net.Conn
	rw     *bufio.ReadWriter
	closed bool
}

type redisReplyError struct{ msg string }

func (e *redisReplyError) Error() string { return e.msg }

// NewRedisClient creates a RESP client for the given address.
func NewRedisClient(addr, password string, db int) *RedisClient {
	return &RedisClient{Addr: addr, Password: password, DB: db, Timeout: 5 * time.Second}
}

// Close closes the underlying connection. The client cannot be used after Close.
func (c *RedisClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return c.closeLocked()
}

func (c *RedisClient) closeLocked() error {
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn = nil
	c.rw = nil
	return err
}

func (c *RedisClient) connectLocked(timeout time.Duration) error {
	conn, err := net.DialTimeout("tcp", c.Addr, timeout)
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
	send := func(cmd ...string) (any, error) {
		if err := writeRESP(rw.Writer, cmd); err != nil {
			return nil, err
		}
		if err := rw.Writer.Flush(); err != nil {
			return nil, err
		}
		return readRESP(rw.Reader)
	}
	if c.Password != "" {
		if _, err := send("AUTH", c.Password); err != nil {
			conn.Close()
			return err
		}
	}
	if c.DB != 0 {
		if _, err := send("SELECT", strconv.Itoa(c.DB)); err != nil {
			conn.Close()
			return err
		}
	}
	c.conn = conn
	c.rw = rw
	return nil
}

// Do sends a command and returns the decoded reply.
func (c *RedisClient) Do(args ...string) (any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, errors.New("redis client closed")
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if c.conn == nil {
			if err := c.connectLocked(timeout); err != nil {
				return nil, err
			}
		}
		if err := c.conn.SetDeadline(time.Now().Add(timeout)); err != nil {
			_ = c.closeLocked()
			lastErr = err
			continue
		}
		if err := writeRESP(c.rw.Writer, args); err != nil {
			_ = c.closeLocked()
			lastErr = err
			continue
		}
		if err := c.rw.Writer.Flush(); err != nil {
			_ = c.closeLocked()
			lastErr = err
			continue
		}
		reply, err := readRESP(c.rw.Reader)
		if err != nil {
			var replyErr *redisReplyError
			if errors.As(err, &replyErr) {
				return nil, err // server-side error reply; connection stays usable
			}
			_ = c.closeLocked()
			lastErr = err
			continue
		}
		return reply, nil
	}
	return nil, lastErr
}

// ScanEach implements RedisScanner using SCAN cursor batches.
func (c *RedisClient) ScanEach(match string, count int, fn func(keys []string) error) error {
	if count <= 0 {
		count = 500
	}
	cursor := "0"
	for {
		reply, err := c.Do("SCAN", cursor, "MATCH", match, "COUNT", strconv.Itoa(count))
		if err != nil {
			return err
		}
		arr, ok := reply.([]any)
		if !ok || len(arr) != 2 {
			return fmt.Errorf("unexpected SCAN reply")
		}
		next, _ := arr[0].(string)
		items, _ := arr[1].([]any)
		keys := make([]string, 0, len(items))
		for _, item := range items {
			if s, ok := item.(string); ok {
				keys = append(keys, s)
			}
		}
		if len(keys) > 0 {
			if err := fn(keys); err != nil {
				return err
			}
		}
		if next == "" || next == "0" {
			return nil
		}
		cursor = next
	}
}

func writeRESP(w *bufio.Writer, args []string) error {
	if _, err := fmt.Fprintf(w, "*%d\r\n", len(args)); err != nil {
		return err
	}
	for _, arg := range args {
		if _, err := fmt.Fprintf(w, "$%d\r\n%s\r\n", len(arg), arg); err != nil {
			return err
		}
	}
	return nil
}

func readRESP(r *bufio.Reader) (any, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return nil, errors.New("empty RESP reply")
	}
	payload := line[1:]
	switch line[0] {
	case '+':
		return payload, nil
	case '-':
		return nil, &redisReplyError{msg: payload}
	case ':':
		return strconv.ParseInt(payload, 10, 64)
	case '$':
		n, err := strconv.Atoi(payload)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := ioReadFull(r, buf); err != nil {
			return nil, err
		}
		return string(buf[:n]), nil
	case '*':
		n, err := strconv.Atoi(payload)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		out := make([]any, n)
		for i := 0; i < n; i++ {
			item, err := readRESP(r)
			if err != nil {
				return nil, err
			}
			out[i] = item
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unexpected RESP reply: %q", line)
	}
}

func ioReadFull(r *bufio.Reader, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := r.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func (c *RedisClient) Get(key string) (string, bool, error) {
	reply, err := c.Do("GET", key)
	if err != nil {
		return "", false, err
	}
	s, ok := reply.(string)
	if !ok {
		return "", false, nil
	}
	return s, true, nil
}

func (c *RedisClient) SetEX(key string, ttlSeconds int, value string) error {
	_, err := c.Do("SETEX", key, strconv.Itoa(ttlSeconds), value)
	return err
}

func (c *RedisClient) Del(keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	_, err := c.Do(append([]string{"DEL"}, keys...)...)
	return err
}

func (c *RedisClient) Exists(key string) (bool, error) {
	reply, err := c.Do("EXISTS", key)
	if err != nil {
		return false, err
	}
	n, _ := reply.(int64)
	return n > 0, nil
}

func (c *RedisClient) Keys(pattern string) ([]string, error) {
	reply, err := c.Do("KEYS", pattern)
	if err != nil {
		return nil, err
	}
	items, _ := reply.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out, nil
}

func (c *RedisClient) HGet(key, field string) (string, bool, error) {
	reply, err := c.Do("HGET", key, field)
	if err != nil {
		return "", false, err
	}
	s, ok := reply.(string)
	if !ok {
		return "", false, nil
	}
	return s, true, nil
}

func (c *RedisClient) HExists(key, field string) (bool, error) {
	reply, err := c.Do("HEXISTS", key, field)
	if err != nil {
		return false, err
	}
	n, _ := reply.(int64)
	return n == 1, nil
}

func (c *RedisClient) HDel(key string, fields ...string) error {
	if len(fields) == 0 {
		return nil
	}
	_, err := c.Do(append([]string{"HDEL", key}, fields...)...)
	return err
}
