package httpapi

import "net/http"

// maxBodyBytes é o limite do corpo. Comporta 100 itens com descrições de 200 letras, mesmo
// todas acentuadas, em UTF-8. Com emojis ou com o escape \uXXXX, o corpo pode passar dele.
const maxBodyBytes = 64 << 10

// LimitBody impede que um corpo enorme ocupe a memória do processo: a leitura além do limite
// falha, e o handleRequestError responde 413. Deve ser o middleware mais externo, porque o
// MaxBytesHandler só fecha a conexão se receber o ResponseWriter original do servidor.
func LimitBody(next http.Handler) http.Handler {
	return http.MaxBytesHandler(next, maxBodyBytes)
}
