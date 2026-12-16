// Comando billing-api executa o serviço de orçamento e pagamento.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/thiagoalmeida88/billing-service/internal/bootstrap"
)

func main() {
	if err := bootstrap.Run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "billing-api:", err)
		os.Exit(1)
	}
}
