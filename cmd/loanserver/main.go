// Command loanserver runs the museum loan application data service.
package main

import (
	"log"
	"net/http"
	"os"

	"museoloan/httpapi"
	"museoloan/loan"
)

func main() {
	addr := os.Getenv("LOAN_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	service := loan.NewService()
	server := httpapi.NewServer(service)

	log.Printf("museum loan service listening on %s", addr)
	if err := http.ListenAndServe(addr, server.Handler()); err != nil {
		log.Fatal(err)
	}
}
