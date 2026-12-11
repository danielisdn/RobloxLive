// robloxtest: kiểm tra tách placeId, tra tên game, liệt kê tiến trình Roblox.
package main

import (
	"context"
	"fmt"
	"os"

	"robloxlive/internal/roblox"
)

func main() {
	id, err := roblox.ParsePlaceID(os.Args[1])
	fmt.Println(id, err)
	fmt.Println(roblox.GameName(context.Background(), id))
	fmt.Println("running pids:", roblox.PIDs())
}
