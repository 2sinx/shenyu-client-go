package shenyu

import (
	"time"

	"github.com/gin-gonic/gin"
)

// Config describes the ShenYu admin HTTP register center and optional Gin app settings.
type Config struct {
	// ServerList accepts ShenYu-style comma-separated admin addresses.
	ServerList  string
	ServerLists []string
	Admin       string
	Username    string
	Password    string
	AppName     string
	ContextPath string
	Host        string
	Port        int

	// Optional AES-CBC parameters compatible with ShenYu Java client password encryption.
	AESSecretKey string
	AESSecretIV  string

	// TokenTTL defaults to 24 hours, matching ShenYu admin JWT expiration.
	TokenTTL time.Duration

	// MetadataDefaults is applied by PersistInterface when a field is not set.
	MetadataDefaults MetaDataRegisterDTO

	HeartbeatInterval time.Duration
	ShutdownTimeout   time.Duration
	ReadHeaderTimeout time.Duration

	Router *gin.Engine
}

// URIRegisterDTO is compatible with ShenYu URIRegisterDTO.
type URIRegisterDTO struct {
	Protocol    string `json:"protocol"`
	AppName     string `json:"appName"`
	ContextPath string `json:"contextPath"`
	RPCType     string `json:"rpcType"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	EventType   string `json:"eventType"`
}

// MetaDataRegisterDTO is compatible with ShenYu MetaDataRegisterDTO.
type MetaDataRegisterDTO struct {
	AppName          string   `json:"appName"`
	ContextPath      string   `json:"contextPath"`
	Path             string   `json:"path"`
	PathDesc         string   `json:"pathDesc"`
	RPCType          string   `json:"rpcType"`
	ServiceName      string   `json:"serviceName"`
	MethodName       string   `json:"methodName"`
	RuleName         string   `json:"ruleName"`
	ParameterTypes   string   `json:"parameterTypes"`
	RPCExt           string   `json:"rpcExt"`
	Enabled          bool     `json:"enabled"`
	Host             string   `json:"host"`
	Port             int      `json:"port"`
	PluginNames      []string `json:"pluginNames,omitempty"`
	RegisterMetaData bool     `json:"registerMetaData,omitempty"`
}

// LoginResponse is the ShenYu admin /platform/login response.
type LoginResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Token       string `json:"token"`
		ExpiredTime int64  `json:"expiredTime"`
	} `json:"data"`
}
