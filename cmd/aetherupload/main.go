// Command aetherupload runs the maintenance commands without a web host:
//
//	aetherupload [-config aetherupload.json] [-base DIR] [-redis ADDR] [-redis-pass PW] [-redis-db N] <command>
//
// Commands: groups | build | clean [days] | publish
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"

	aetherupload "github.com/erikwang2013/aetherupload-go"
)

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: aetherupload [-config aetherupload.json] [-base DIR] [-redis ADDR] [-redis-pass PW] [-redis-db N] <groups|build|clean [days]|publish>")
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("aetherupload", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "aetherupload.json", "path to the JSON config")
	basePath := flags.String("base", "", "override base_path (project root)")
	redisAddr := flags.String("redis", "", "Redis address host:port (enables instant completion / build)")
	redisPass := flags.String("redis-pass", "", "Redis password")
	redisDB := flags.Int("redis-db", 0, "Redis database number")
	if err := flags.Parse(args); err != nil {
		return 2
	}

	rest := flags.Args()
	if len(rest) == 0 {
		usage(stderr)
		return 2
	}

	cfg := aetherupload.Config{}
	data, err := os.ReadFile(*configPath)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &cfg); err != nil {
			fmt.Fprintf(stderr, "Error: invalid config %s: %v\n", *configPath, err)
			return 1
		}
	case os.IsNotExist(err):
		fmt.Fprintf(stderr, "config %s not found, using shipped defaults\n", *configPath)
	default:
		fmt.Fprintf(stderr, "Error: cannot read config %s: %v\n", *configPath, err)
		return 1
	}
	if *basePath != "" {
		cfg.BasePath = *basePath
	}
	if *redisAddr != "" {
		cfg.Redis = aetherupload.NewRedisClient(*redisAddr, *redisPass, *redisDB)
		if client, ok := cfg.Redis.(*aetherupload.RedisClient); ok {
			defer client.Close()
		}
	}
	svc := aetherupload.New(cfg)

	switch rest[0] {
	case "groups":
		return svc.ListGroups(stdout)
	case "build":
		return svc.BuildRedisHashes(stdout)
	case "clean":
		days := 2
		if len(rest) > 1 {
			n, err := strconv.Atoi(rest[1])
			if err != nil {
				fmt.Fprintf(stderr, "Error: invalid days %q\n", rest[1])
				return 1
			}
			days = n
		}
		return svc.CleanUpDirectory(stdout, days)
	case "publish":
		return svc.Publish(stdout)
	default:
		usage(stderr)
		return 2
	}
}
