package cache_test

import (
	"fmt"

	"github.com/coocood/freecache"

	"github.com/v-grabko1999/cache"
	"github.com/v-grabko1999/cache/drivers"
)

func Example() {
	c := cache.NewCache(drivers.NewFreeCacheDriver(freecache.NewCache(1 << 20)))
	defer c.Close()

	if err := c.Set([]byte("answer"), []byte("42"), 60); err != nil {
		panic(err)
	}
	value, exists, err := c.Get([]byte("answer"))
	fmt.Println(string(value), exists, err)

	// Output: 42 true <nil>
}

func ExampleCache_Chunk() {
	type profile struct {
		Name string
	}

	c := cache.NewCache(drivers.NewFreeCacheDriver(freecache.NewCache(1 << 20)))
	defer c.Close()

	chunk, err := c.Chunk("settings", 60)
	if err != nil {
		panic(err)
	}
	if err := chunk.Set([]byte("profile"), profile{Name: "operator"}); err != nil {
		panic(err)
	}
	if err := chunk.SaveChanges(); err != nil {
		panic(err)
	}

	reloaded, err := c.Chunk("settings", 60)
	if err != nil {
		panic(err)
	}
	var got profile
	exists, err := reloaded.Get([]byte("profile"), &got)
	fmt.Println(got.Name, exists, err)

	// Output: operator true <nil>
}
