package aetherupload

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// RedisClient is a minimal RESP2 client implementing the Redis port with a
// connection per command (enough for instant-completion lookups/writes).
type RedisClient struct {
	Addr     string
	Password string
	DB       int
	Timeout  time.Duration
}

// NewRedisClient creates a RESP client for the given address.
func NewRedisClient(addr, password string, db int) *RedisClient {
	return &RedisClient{Addr: addr, Password: password, DB: db, Timeout: 5 * time.Second}
}

// Do sends a command and returns the decoded reply.
func (c *RedisClient) Do(args ...string) (any, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	conn, err := net.DialTimeout("tcp", c.Addr, timeout)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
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
			return nil, err
		}
	}
	if c.DB != 0 {
		if _, err := send("SELECT", strconv.Itoa(c.DB)); err != nil {
			return nil, err
		}
	}
	return send(args...)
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
		return nil, errors.New(payload)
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
