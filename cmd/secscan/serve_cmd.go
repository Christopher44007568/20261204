package main

import (
	"flag"
	"fmt"
	"net/http"

	"emailsafe/internal/mockapi"
)

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:8641", "mock API 监听地址（默认仅本机）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	srv := &http.Server{Addr: *addr, Handler: mockapi.NewHandler()}
	fmt.Printf("mock API 启动于 http://%s（纯本地，不发起外部请求）\n", *addr)
	fmt.Println("端点: GET /healthz | POST /api/v1/templates/scan | GET /api/v1/templates/scan/empty")
	return srv.ListenAndServe()
}
