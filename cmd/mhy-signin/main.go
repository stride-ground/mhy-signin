package main

import (
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/stride-ground/mhy-signin/internal/auth"
	"github.com/stride-ground/mhy-signin/internal/buildinfo"
	"github.com/stride-ground/mhy-signin/internal/config"
	"github.com/stride-ground/mhy-signin/internal/runner"
	"github.com/stride-ground/mhy-signin/internal/sched"
	"github.com/stride-ground/mhy-signin/internal/sec"
	"github.com/stride-ground/mhy-signin/internal/store"
	"github.com/stride-ground/mhy-signin/internal/web"
	"github.com/stride-ground/mhy-signin/pluginapi"
)

func main() {
	cfg := config.Load()
	if err := config.ValidatePositiveIntEnv(pluginapi.EnvMaxMessageBytes, pluginapi.EnvMaxStdoutBytes, pluginapi.EnvMaxHTTPResponseBytes, pluginapi.EnvMaxCapabilityCalls, pluginapi.EnvMaxLogBytes, pluginapi.EnvRunSecondsCap); err != nil {
		log.Fatalf("插件传输配置无效: %v", err)
	}
	pluginLimits := pluginapi.RuntimeLimits{MaxMessageBytes: cfg.PluginMaxMessageBytes, MaxStdoutBytes: cfg.PluginMaxStdoutBytes, MaxHTTPResponseBytes: cfg.PluginHTTPResponseBytes, MaxCapabilityCalls: cfg.PluginMaxCapabilityCalls, MaxLogBytes: cfg.PluginMaxLogBytes, RunSecondsCap: cfg.PluginRunSecondsCap}
	if err := pluginapi.ValidateRuntimeLimits(pluginLimits); err != nil {
		log.Fatalf("插件传输配置无效: %v", err)
	}
	if len(cfg.SecretKeyRing) == 0 {
		log.Fatal("MHY_SECRET_KEY 未配置；请生成 Fernet key 后启动")
	}
	box, err := sec.NewSecretBox(cfg.SecretKeyRing)
	if err != nil {
		log.Fatalf("secret key 配置无效: %v", err)
	}
	db, err := store.Open(cfg.DatabasePath)
	if err != nil {
		log.Fatalf("数据库初始化失败: %v", err)
	}
	defer db.Close()
	if err := web.BootstrapAdmin(db, cfg.AdminUsername, cfg.AdminPassword); err != nil {
		log.Fatalf("管理员初始化失败: %v", err)
	}
	authm := auth.NewManager()
	rm := runner.NewManager(db, box, cfg.ScheduleTimezone, cfg.SMTPPassword)
	rm.ConfigurePlugins(cfg.PluginRoot, buildinfo.Version, pluginLimits)
	if err := rm.ScanPlugins(); err != nil {
		log.Printf("插件扫描状态写入失败: %v", err)
	}
	if err := rm.BootstrapPluginSelection("bbs", cfg.PluginBBS); err != nil {
		log.Fatalf("BBS 插件 bootstrap 配置无效: %v", err)
	}
	if err := rm.BootstrapPluginSelection("game.cn", cfg.PluginGameCN); err != nil {
		log.Fatalf("国服游戏插件 bootstrap 配置无效: %v", err)
	}
	sc := sched.New(db, rm, cfg.ScheduleTimezone)
	sc.Start()
	srv := web.NewServer(cfg, db, box, authm, rm, sc)
	addr := cfg.Host + ":" + cfg.Port
	httpServer := &http.Server{Addr: addr, Handler: srv}
	go func() {
		log.Printf("mhy-signin listening on http://%s", addr)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP server failed: %v", err)
		}
	}()
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	<-ch
	sc.Stop()
	rm.Close()
	_ = httpServer.Close()
}
