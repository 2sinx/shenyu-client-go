package shenyugin

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	shenyu "shenyu-client-go"
)

const (
	defaultAdmin             = "http://localhost:9095"
	defaultUsername          = "admin"
	defaultPassword          = "123456"
	defaultAppName           = "gin-demo"
	defaultContextPath       = "/gin-demo"
	defaultPort              = 8082
	defaultHeartbeatInterval = 30 * time.Second
	defaultShutdownTimeout   = 10 * time.Second
	defaultReadHeaderTimeout = 5 * time.Second
)

// Config contains the common ShenYu and Gin application settings.
type Config struct {
	Admin       string
	Username    string
	Password    string
	AppName     string
	ContextPath string
	Host        string
	Port        int

	HeartbeatInterval time.Duration
	ShutdownTimeout   time.Duration
	ReadHeaderTimeout time.Duration

	Router *gin.Engine
}

// App wraps a Gin engine and keeps ShenYu registration lifecycle out of business startup code.
type App struct {
	Config     Config
	Client     *shenyu.Client
	Router     *gin.Engine
	uri        shenyu.URIRegisterDTO
	interfaces []shenyu.MetaDataRegisterDTO
}

// New creates an App with explicit configuration.
func New(config Config) (*App, error) {
	config = withDefaults(config)
	router := config.Router
	if router == nil {
		router = gin.Default()
	}

	client, err := shenyu.NewClient(shenyu.Config{
		ServerList: config.Admin,
		Username:   config.Username,
		Password:   config.Password,
		MetadataDefaults: shenyu.MetaDataRegisterDTO{
			AppName:     config.AppName,
			ContextPath: config.ContextPath,
			ServiceName: config.AppName,
			Host:        config.Host,
			Port:        config.Port,
		},
	})
	if err != nil {
		return nil, err
	}

	uri := shenyu.URIRegisterDTO{
		Protocol:    "http",
		AppName:     config.AppName,
		ContextPath: config.ContextPath,
		RPCType:     shenyu.RPCTypeHTTP,
		Host:        config.Host,
		Port:        config.Port,
		EventType:   shenyu.EventRegister,
	}

	return &App{
		Config: config,
		Client: client,
		Router: router,
		uri:    uri,
	}, nil
}

// Engine returns the underlying Gin engine for advanced route configuration.
func (a *App) Engine() *gin.Engine {
	return a.Router
}

// GET registers a Gin GET route and its ShenYu metadata.
func (a *App) GET(path string, pathDesc string, handlers ...gin.HandlerFunc) gin.IRoutes {
	return a.Handle(http.MethodGet, path, pathDesc, handlers...)
}

// POST registers a Gin POST route and its ShenYu metadata.
func (a *App) POST(path string, pathDesc string, handlers ...gin.HandlerFunc) gin.IRoutes {
	return a.Handle(http.MethodPost, path, pathDesc, handlers...)
}

// PUT registers a Gin PUT route and its ShenYu metadata.
func (a *App) PUT(path string, pathDesc string, handlers ...gin.HandlerFunc) gin.IRoutes {
	return a.Handle(http.MethodPut, path, pathDesc, handlers...)
}

// DELETE registers a Gin DELETE route and its ShenYu metadata.
func (a *App) DELETE(path string, pathDesc string, handlers ...gin.HandlerFunc) gin.IRoutes {
	return a.Handle(http.MethodDelete, path, pathDesc, handlers...)
}

// Handle registers a Gin route and records the matching ShenYu metadata.
func (a *App) Handle(method string, path string, pathDesc string, handlers ...gin.HandlerFunc) gin.IRoutes {
	a.interfaces = append(a.interfaces, shenyu.MetaDataRegisterDTO{
		Path:       path,
		PathDesc:   pathDesc,
		MethodName: method,
	})
	return a.Router.Handle(method, path, handlers...)
}

// Run registers the service to ShenYu, starts heartbeat, runs Gin, and unregisters on shutdown.
func (a *App) Run(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := a.register(ctx); err != nil {
		return err
	}

	signalCtx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	server := &http.Server{
		Addr:              ":" + strconv.Itoa(a.Config.Port),
		Handler:           a.Router,
		ReadHeaderTimeout: a.Config.ReadHeaderTimeout,
	}

	go a.sendHeartbeat(signalCtx)
	go func() {
		log.Printf("gin server listening on %s", server.Addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("listen gin server: %v", err)
			stop()
		}
	}()

	<-signalCtx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), a.Config.ShutdownTimeout)
	defer cancel()

	return errors.Join(a.Client.Close(shutdownCtx), server.Shutdown(shutdownCtx))
}

func (a *App) register(ctx context.Context) error {
	if err := a.Client.PersistURI(ctx, a.uri); err != nil {
		return err
	}
	for _, metadata := range a.interfaces {
		if err := a.Client.PersistInterface(ctx, metadata); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) sendHeartbeat(ctx context.Context) {
	ticker := time.NewTicker(a.Config.HeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := a.Client.SendHeartbeat(ctx, a.uri); err != nil {
				log.Printf("send heartbeat to shenyu failed appName=%s host=%s port=%d: %v", a.uri.AppName, a.uri.Host, a.uri.Port, err)
				continue
			}
			log.Printf("send heartbeat to shenyu success appName=%s host=%s port=%d", a.uri.AppName, a.uri.Host, a.uri.Port)
		}
	}
}

func withDefaults(config Config) Config {
	if config.Admin == "" {
		config.Admin = defaultAdmin
	}
	if config.Username == "" {
		config.Username = defaultUsername
	}
	if config.Password == "" {
		config.Password = defaultPassword
	}
	if config.AppName == "" {
		config.AppName = defaultAppName
	}
	if config.ContextPath == "" {
		config.ContextPath = defaultContextPath
	}
	if config.Host == "" {
		config.Host = resolveHost(config.Admin)
	}
	if config.Port == 0 {
		config.Port = defaultPort
	}
	if config.HeartbeatInterval == 0 {
		config.HeartbeatInterval = defaultHeartbeatInterval
	}
	if config.ShutdownTimeout == 0 {
		config.ShutdownTimeout = defaultShutdownTimeout
	}
	if config.ReadHeaderTimeout == 0 {
		config.ReadHeaderTimeout = defaultReadHeaderTimeout
	}
	return config
}

func resolveHost(adminServers string) string {
	if host := routeLocalIPv4(adminServers); host != "" {
		log.Printf("resolved service host from route: %s", host)
		return host
	}
	if host := interfaceIPv4(); host != "" {
		log.Printf("resolved service host from network interface: %s", host)
		return host
	}
	log.Printf("resolve service host failed, fallback to 127.0.0.1")
	return "127.0.0.1"
}

func routeLocalIPv4(adminServers string) string {
	for _, server := range strings.Split(adminServers, ",") {
		server = strings.TrimSpace(server)
		if server == "" {
			continue
		}
		parsed, err := url.Parse(server)
		if err != nil || parsed.Hostname() == "" {
			continue
		}

		port := parsed.Port()
		if port == "" {
			port = "80"
			if parsed.Scheme == "https" {
				port = "443"
			}
		}
		conn, err := net.DialTimeout("udp", net.JoinHostPort(parsed.Hostname(), port), time.Second)
		if err != nil {
			continue
		}
		localAddr := conn.LocalAddr()
		_ = conn.Close()

		udpAddr, ok := localAddr.(*net.UDPAddr)
		if !ok {
			continue
		}
		ip := udpAddr.IP.To4()
		if ip == nil || ip.IsLoopback() {
			continue
		}
		return ip.String()
	}
	return ""
}

func interfaceIPv4() string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipNet.IP.To4()
			if ip == nil || ip.IsLoopback() {
				continue
			}
			return ip.String()
		}
	}
	return ""
}
