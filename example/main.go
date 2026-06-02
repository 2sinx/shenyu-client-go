package main

import (
	"context"
	"log"
	"net/http"

	shenyu "github.com/2sinx/shenyu-client-go"
	"github.com/gin-gonic/gin"
)

var shenyuConfig = shenyu.Config{
	Admin:       "http://localhost:9095",
	Username:    "admin",
	Password:    "123456",
	AppName:     "gin-demo",
	ContextPath: "/gin-demo",
	Port:        8082,
}

func hello(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message": "hello from gin",
	})
}

func main() {
	gin.SetMode(gin.ReleaseMode)
	app, err := shenyu.New(shenyuConfig)
	if err != nil {
		log.Fatalf("create shenyu gin app: %v", err)
	}
	app.GET("/hello", "gin hello api", hello)
	if err := app.Run(context.Background()); err != nil {
		log.Fatalf("run shenyu gin app: %v", err)
	}
}
