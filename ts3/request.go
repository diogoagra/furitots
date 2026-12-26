package ts3

import (
	"errors"
	"regexp"
	"strconv"
	"sync"
	"time"
)

// Pedidos com resposta. O servidor encerra a resposta de todo comando que
// leva um return_code com uma linha "error" (id=0 quando deu certo); as
// linhas de dados (listas) chegam antes dela. Um pedido por vez.

const requestTimeout = 8 * time.Second

type pendingRequest struct {
	code    string
	collect map[string]bool
	items   []map[string]string
	done    chan error
}

type requester struct {
	serial sync.Mutex // um pedido por vez
	mu     sync.Mutex
	cur    *pendingRequest
	next   int
}

// request envia um comando e espera o servidor confirmar. Devolve os itens
// das linhas cujo nome está em collect (ex.: "notifyfilelist"). Uma recusa por
// falta de permissão vem com o nome da permissão que faltou.
func (c *Client) request(cmd string, collect ...string) ([]map[string]string, error) {
	items, err := c.requestOnce(cmd, collect...)
	return items, c.explain(err)
}

// maxFloodWait é o quanto se espera calado quando o servidor pede calma. Depois
// de uma série de recusas ele chega a pedir meio minuto: aí é melhor dizer.
const maxFloodWait = 4 * time.Second

// ask é o request das telas de administração, que fazem vários pedidos
// seguidos: se o servidor reclamar do excesso (o comando não é executado),
// espera o tempo que ele pede, se for pouco, e tenta de novo.
func (c *Client) ask(cmd string, collect ...string) ([]map[string]string, error) {
	for attempt := 0; ; attempt++ {
		items, err := c.requestOnce(cmd, collect...)
		var se *ServerError
		if !errors.As(err, &se) || !se.Flood() {
			return items, c.explain(err)
		}
		wait := se.retryIn()
		if attempt >= 4 || wait > maxFloodWait {
			return items, err
		}
		time.Sleep(wait + 100*time.Millisecond)
	}
}

var retryIn = regexp.MustCompile(`(\d{1,6}) ?ms`)

// retryIn lê quanto o servidor pede para esperar ("retry in 1834ms").
func (e *ServerError) retryIn() time.Duration {
	if m := retryIn.FindStringSubmatch(e.Extra); m != nil {
		return time.Duration(atoi(m[1])) * time.Millisecond
	}
	return 1500 * time.Millisecond
}

func (c *Client) requestOnce(cmd string, collect ...string) ([]map[string]string, error) {
	s := c.session()
	if s == nil || !s.connected.Load() {
		return nil, errors.New("não conectado")
	}
	c.req.serial.Lock()
	defer c.req.serial.Unlock()

	p := &pendingRequest{collect: make(map[string]bool), done: make(chan error, 1)}
	for _, name := range collect {
		p.collect[name] = true
	}
	c.req.mu.Lock()
	c.req.next++
	p.code = "rq" + strconv.Itoa(c.req.next)
	c.req.cur = p
	c.req.mu.Unlock()
	defer func() {
		c.req.mu.Lock()
		c.req.cur = nil
		c.req.mu.Unlock()
	}()

	s.sendCommand(cmd + " return_code=" + p.code)
	select {
	case err := <-p.done:
		return p.items, err
	case <-s.done:
		return nil, errors.New("conexão encerrada")
	case <-time.After(requestTimeout):
		return nil, errors.New("o servidor não respondeu")
	}
}

// requestLine entrega uma linha recebida ao pedido em andamento. Devolve true
// se a linha era dele (e não deve seguir para o tratamento normal).
func (c *Client) requestLine(name string, items []map[string]string) bool {
	c.req.mu.Lock()
	defer c.req.mu.Unlock()
	p := c.req.cur
	if p == nil {
		return false
	}
	if name == "error" {
		if len(items) == 0 || items[0]["return_code"] != p.code {
			return false
		}
		var err error
		if id := items[0]["id"]; id != "" && id != "0" {
			err = serverError(items[0])
		}
		c.req.cur = nil
		p.done <- err
		return true
	}
	if p.collect[name] {
		p.items = append(p.items, items...)
		return true
	}
	return false
}
