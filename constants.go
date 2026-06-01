package shenyu

const (
	loginPath           = "/platform/login"
	metaPath            = "/shenyu-client/register-metadata"
	uriPath             = "/shenyu-client/register-uri"
	apiDocPath          = "/shenyu-client/register-apiDoc"
	discoveryConfigPath = "/shenyu-client/register-discoveryConfig"
	offlinePath         = "/shenyu-client/offline"

	headerAccessToken = "X-Access-Token"

	typeURI             = "uri"
	typeMeta            = "metadata"
	typeAPIDoc          = "apiDoc"
	typeDiscoveryConfig = "discovery"
	typeHeartbeat       = "heartbeat"

	responseSuccess = "success"
	eventHeartbeat  = "HEARTBEAT"
	eventDeleted    = "DELETED"
	eventOffline    = "OFFLINE"
)

const (
	// EventRegister marks a normal service registration event.
	EventRegister = "REGISTER"
	// EventHeartbeat marks a service heartbeat event.
	EventHeartbeat = eventHeartbeat
	// EventDeleted marks a service instance deletion event.
	EventDeleted = eventDeleted
	// EventOffline marks an API doc offline event.
	EventOffline = eventOffline

	// RPCTypeHTTP is ShenYu's HTTP rpcType value.
	RPCTypeHTTP = "http"
)
