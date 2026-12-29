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
	"os"
	"strconv"

	aetherupload "github.com/erikwang2013/aetherupload-go"
)

func usage() {
	fmt.Fprintln(os.Stderr, "usage: aetherupload [-config aetherupload.json] [-base DIR] [-redis ADDR] [-redis-pass PW] [-redis-db N] <groups|build|clean [days]|publish>")
}

func main() {
	configPath := flag.String("config", "aetherupload.json", "path to the JSON config")
	basePath := flag.String("base", "", "override base_path (project root)")
	redisAddr := flag.String("redis", "", "Redis address host:port (enables instant completion / build)")
	redisPass := flag.String("redis-pass", "", "Redis password")
	redisDB := flag.Int("redis-db", 0, "Redis database number")
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}

	cfg := aetherupload.Config{}
	data, err := os.ReadFile(*configPath)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &cfg); err != nil {
			fmt.Fprintf(os.Stderr, "Error: invalid config %s: %v\n", *configPath, err)
			os.Exit(1)
		}
	case os.IsNotExist(err):
		fmt.Fprintf(os.Stderr, "config %s not found, using shipped defaults\n", *configPath)
	default:
		fmt.Fprintf(os.Stderr, "Error: cannot read config %s: %v\n", *configPath, err)
		os.Exit(1)
	}
	if *basePath != "" {
		cfg.BasePath = *basePath
	}
	if *redisAddr != "" {
		cfg.Redis = aetherupload.NewRedisClient(*redisAddr, *redisPass, *redisDB)
	}
	svc := aetherupload.New(cfg)

	switch args[0] {
	case "groups":
		os.Exit(svc.ListGroups(os.Stdout))
	case "build":
		os.Exit(svc.BuildRedisHashes(os.Stdout))
	case "clean":
		days := 2
		if len(args) > 1 {
			n, err := strconv.Atoi(args[1])
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: invalid days %q\n", args[1])
				os.Exit(1)
			}
			days = n
		}
		os.Exit(svc.CleanUpDirectory(os.Stdout, days))
	case "publish":
		os.Exit(svc.Publish(os.Stdout))
	default:
		usage()
		os.Exit(2)
	}
}
