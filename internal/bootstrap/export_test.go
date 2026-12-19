package bootstrap

// Os testes usam a montagem da API com um log próprio, sem subir o processo inteiro, e a
// regra do relógio com um instante fixo.
var (
	Clock      = clock
	Truncated  = truncated
	NewHandler = newHandler
)
