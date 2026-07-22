package server

import (
	"fmt"
	"log"
)

func recoverServerGoroutine(name string, report func(string)) {
	if value := recover(); value != nil {
		message := fmt.Sprintf("%s panic: %v", name, value)
		log.Printf("%s", message)
		if report != nil {
			report(message)
		}
	}
}
