package main

import (
	"log"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/server"
)

func main() {
	if err := server.Run(); err != nil {
		log.Fatal(err)
	}
}
