package main

import (
	"context"
	"flag"
	"log"
	"time"

	"server-monitor/internal/client"
)

func main() {
	configPath := flag.String("config", "configs/client.json", "path to client config")
	flag.Parse()

	cfg, err := client.LoadConfig(*configPath)
	if err != nil {
		log.Fatalf("load config failed: %v", err)
	}

	log.Printf("client=%s server=%s interval=%ds", cfg.ClientName, cfg.ServerURL, cfg.IntervalSeconds)
	ticker := time.NewTicker(time.Duration(cfg.IntervalSeconds) * time.Second)
	defer ticker.Stop()

	for {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		report := client.Collect(ctx, cfg)
		err = client.SendReport(ctx, cfg.ServerURL, report)
		cancel()
		if err != nil {
			log.Printf("send report failed: %v", err)
		} else {
			log.Printf("report sent: %s", report.Timestamp.Format(time.RFC3339))
		}
		<-ticker.C
	}
}
