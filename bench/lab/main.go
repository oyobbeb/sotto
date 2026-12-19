// lab drives the voice delay bench. See README.md.
package main

import (
	"fmt"
	"os"
)

func main() {
	cmds := map[string]func() error{"ruler": ruler, "quick": quick, "codec": codec, "floor": floor, "settings": settings,
		"player": player, "events": events, "networks": networks, "loss": loss, "processing": processing,
		"turn": turn, "connect": connect, "endings": endings, "revokes": revokes, "restart": restart, "record": record}
	if len(os.Args) < 2 || cmds[os.Args[1]] == nil {
		fmt.Fprintln(os.Stderr, "usage: lab ruler | quick | codec | floor | settings | player | events | networks | loss | processing | turn | connect | endings | revokes | restart")
		os.Exit(2)
	}
	if err := cmds[os.Args[1]](); err != nil {
		fmt.Fprintln(os.Stderr, "lab:", err)
		os.Exit(1)
	}
}
