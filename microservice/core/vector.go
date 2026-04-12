package core

import (
	"github.com/allotroper/floqex/microservice/library/console"
	"github.com/allotroper/floqex/microservice/library/vector"
)

func SetupVector() {
	driver := Config().Vector.Driver

	var store vector.Store
	var err error
	switch driver {
	case "weaviate":
		store, err = vector.SetupWeaviate()
		if err != nil {
			console.Exit("Setup Vector Error: " + err.Error())
			return
		}
	default:
		console.Exit("Vector driver not found: " + driver)
	}
	vector.InitWithVectorStore(store)
}
