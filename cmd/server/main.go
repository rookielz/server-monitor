package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"server-monitor/internal/server"
)

func main() {
	configPath := flag.String("config", "configs/server.json", "path to server config")
	flag.Parse()

	cfg, err := server.LoadConfig(*configPath)
	if err != nil {
		log.Fatalf("load config failed: %v", err)
	}

	store := server.NewStore(time.Duration(cfg.RetentionSeconds) * time.Second)
	auth := server.NewAuth(cfg.Username, cfg.Password)
	notifier, err := server.NewNotifyService(cfg.DBPath, cfg.Notify, cfg.Proxy)
	if err != nil {
		log.Fatalf("init notify service failed: %v", err)
	}
	defer notifier.Close()

	hs := server.NewHTTPServer(store, auth, notifier, cfg.StaticDir)
	mux := http.NewServeMux()
	hs.Register(mux)

	log.Printf("server listening at %s", cfg.Addr)
	if err = http.ListenAndServe(cfg.Addr, mux); err != nil {
		log.Fatal(err)
	}
}
