// Command systemcatalog snapshots the server's operation table for the iOS app.
package main

import (
	"encoding/json"
	"log"
	"os"

	"github.com/orbipin/orbipin/server/internal/model"
)

func main() {
	data, err := json.MarshalIndent(model.SystemCapabilities, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	if err = os.WriteFile("../../../apple/OrbiPinApp/Resources/SystemCapabilities.json", append(data, '\n'), 0644); err != nil {
		log.Fatal(err)
	}
}
