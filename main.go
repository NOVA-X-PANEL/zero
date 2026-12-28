package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		return
	}
	switch os.Args[1] {
	case "serve":
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		cfgPath := fs.String("config", "/etc/zero/config.json", "config path")
		fs.Parse(os.Args[2:])
		serve(*cfgPath)
	case "init":
		fs := flag.NewFlagSet("init", flag.ExitOnError)
		cfgPath := fs.String("config", "/etc/zero/config.json", "config path")
		listen := fs.String("listen", "0.0.0.0:7788", "panel listen")
		pass := fs.String("password", "", "admin password (generated if empty)")
		fs.Parse(os.Args[2:])
		initConfig(*cfgPath, *listen, *pass)
	case "passwd":
		fs := flag.NewFlagSet("passwd", flag.ExitOnError)
		cfgPath := fs.String("config", "/etc/zero/config.json", "config path")
		fs.Parse(os.Args[2:])
		cfg, err := loadConfig(*cfgPath)
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		pw := randHex(9)
		if fs.NArg() > 0 {
			pw = fs.Arg(0)
		}
		cfg.PassSalt, cfg.PassHash = hashPassword(pw)
		cfg.Secret = randHex(32)
		saveConfig(*cfgPath, cfg)
		fmt.Printf("new admin password: %s\n(restart zero to apply)\n", pw)
	case "version":
		fmt.Println("zero", Version)
	default:
		usage()
	}
}

func usage() {
	fmt.Println(`zero — direct-download (free-upload) link builder, no license
usage:
  zero serve  [--config /etc/zero/config.json]
  zero init   [--listen 0.0.0.0:7788] [--password PW]
  zero passwd [PW] | version`)
}

func initConfig(cfgPath, listen, pass string) {
	if _, err := os.Stat(cfgPath); err == nil {
		fmt.Println("config already exists:", cfgPath)
		return
	}
	generated := false
	if pass == "" {
		pass = randHex(9)
		generated = true
	}
	salt, hash := hashPassword(pass)
	cfg := &Config{Listen: listen, AdminUser: "admin", PassSalt: salt, PassHash: hash, Secret: randHex(32)}
	if err := saveConfig(cfgPath, cfg); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	fmt.Printf("zero initialized\n  panel: http://<server-ip>%s\n  user:  admin\n", listen[strings.LastIndex(listen, ":"):])
	if generated {
		fmt.Printf("  password: %s\n", pass)
	}
}
