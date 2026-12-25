package main

import (
	"flag"
	"log"
	"net/http"
	"os"

	"github.com/joshp123/gohome/internal/config"
	"github.com/joshp123/gohome/internal/core"
	"github.com/joshp123/gohome/internal/plugins"
	"github.com/joshp123/gohome/internal/server"

	registryv1 "github.com/joshp123/gohome/proto/gen/registry/v1"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	buildVersion = "dev"
	buildCommit  = "unknown"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "oauth" {
		oauthMain(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "roborock" {
		roborockMain(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "backfill" {
		backfillMain(os.Args[2:])
		return
	}

	flags := flag.NewFlagSet("gohome", flag.ExitOnError)
	configPath := flags.String("config", config.DefaultPath, "Path to config.pbtxt")
	_ = flags.Parse(os.Args[1:])

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	configuredPlugins := plugins.Compiled(cfg)
	if err := core.RequireCompiled(configuredPlugins, config.ConfiguredPluginIDs(cfg)); err != nil {
		log.Fatalf("plugins: %v", err)
	}
	activePlugins := core.ObservePlugins(configuredPlugins)

	grpcServer, err := server.NewGRPCServer(cfg.Core.GrpcAddr)
	if err != nil {
		log.Fatalf("grpc listen: %v", err)
	}
	registryv1.RegisterRegistryServer(grpcServer.Server, core.NewRegistryService(activePlugins))
	for _, plugin := range activePlugins {
		plugin.RegisterGRPC(grpcServer.Server)
	}

	metricsRegistry := core.MetricsRegistry(activePlugins)
	buildInfo := prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "gohome_build_info",
		Help: "Build information",
		ConstLabels: prometheus.Labels{
			"version": buildVersion,
			"commit":  buildCommit,
		},
	}, func() float64 { return 1 })
	metricsRegistry.MustRegister(buildInfo)
	coreMetrics := core.MetricsRegistry(nil)
	coreMetrics.MustRegister(buildInfo)

	httpMux := http.NewServeMux()
	httpMux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	httpMux.Handle("/metrics", metricsHandler(metricsRegistry))
	httpMux.Handle("/metrics/core", metricsHandler(coreMetrics))
	for _, plugin := range activePlugins {
		registry := prometheus.NewRegistry()
		for _, collector := range plugin.Collectors() {
			registry.MustRegister(collector)
		}
		httpMux.Handle("/metrics/"+plugin.ID(), metricsHandler(registry))
		plugin.RegisterHTTP(httpMux)
	}

	go func() {
		if err := http.ListenAndServe(cfg.Core.HttpAddr, httpMux); err != nil {
			log.Fatalf("http serve: %v", err)
		}
	}()

	if err := grpcServer.Serve(); err != nil {
		log.Fatalf("grpc serve: %v", err)
	}
}

func metricsHandler(registry *prometheus.Registry) http.Handler {
	return promhttp.HandlerFor(registry, promhttp.HandlerOpts{})
}
