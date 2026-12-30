To install the library, use the following command:

```shell
go get github.com/go-api-libs/freepublicapis/pkg/freepublicapis
```

The API needs no key, and answers up to 1000 calls a day.

### Example: An API at Random

```go
package main

import (
	"context"
	"fmt"

	"github.com/go-api-libs/freepublicapis/pkg/freepublicapis"
)

func main() {
	c, err := freepublicapis.NewClient()
	if err != nil {
		panic(err)
	}

	a, err := c.GetRandomAPI(context.Background())
	if err != nil {
		panic(err)
	}

	fmt.Printf("%s %s: %s\n", a.Emoji, a.Title, a.Description)
}
```

`ListAPIs` lists as many as you ask for, the best, newest, fastest or most popular first, and `GetAPI` gets one by its ID. For tests, package `freepublicapistest` starts a server that answers as your test says, and a client that calls it.
