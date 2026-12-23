package contract

import (
	"fmt"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

type Registrar struct {
	router  gin.IRoutes
	engine  *gin.Engine
	service Service

	pathPrefix string

	mu  *sync.Mutex
	out *[]RoutePolicy
}

func basePath(r gin.IRoutes) string {
	type basePather interface{ BasePath() string }
	if bp, ok := r.(basePather); ok {
		return bp.BasePath()
	}
	return ""
}

func NewRegistrar(router gin.IRoutes, engine *gin.Engine, service Service, out *[]RoutePolicy) *Registrar {
	if router == nil {
		panic("contract.NewRegistrar: router is required")
	}
	return &Registrar{
		router:     router,
		engine:     engine,
		service:    service,
		pathPrefix: basePath(router),
		mu:         &sync.Mutex{},
		out:        out,
	}
}

func (r *Registrar) Group(relativePath string, mw ...gin.HandlerFunc) *Registrar {
	g, ok := r.router.(interface {
		Group(string, ...gin.HandlerFunc) *gin.RouterGroup
	})
	if !ok {
		panic("contract.Registrar.Group: underlying router does not support Group")
	}
	child := g.Group(relativePath, mw...)
	return &Registrar{
		router:     child,
		engine:     r.engine,
		service:    r.service,
		pathPrefix: child.BasePath(),
		mu:         r.mu,
		out:        r.out,
	}
}

func (r *Registrar) Use(mw ...gin.HandlerFunc) {
	r.router.Use(mw...)
}

func (r *Registrar) Underlying() gin.IRoutes { return r.router }

func (r *Registrar) Service() Service { return r.service }

func (r *Registrar) Register(method, path string, p RoutePolicy, handler gin.HandlerFunc, mw ...gin.HandlerFunc) {
	if handler == nil {
		panic(fmt.Sprintf("contract.Registrar.Register: nil handler for %s %s", method, path))
	}
	if method = strings.ToUpper(strings.TrimSpace(method)); method == "" {
		panic("contract.Registrar.Register: method is required")
	}
	if path != "" && !strings.HasPrefix(path, "/") {
		panic(fmt.Sprintf("contract.Registrar.Register: path must start with '/', got %q", path))
	}

	p.Method = method
	p.Path = joinPath(r.pathPrefix, path)
	p.Service = r.service

	if r.out != nil {
		r.mu.Lock()
		*r.out = append(*r.out, p)
		r.mu.Unlock()
	} else {
		recordPolicy(p)
	}

	chain := append(append([]gin.HandlerFunc{}, mw...), handler)
	r.router.Handle(method, path, chain...)
}

func (r *Registrar) RegisterFallback(handler gin.HandlerFunc) {
	if r.engine == nil {
		panic("contract.Registrar.RegisterFallback: requires root engine registrar")
	}
	r.engine.NoRoute(handler)
}

var catchAllMethods = []string{
	"GET", "POST", "PUT", "PATCH", "DELETE",
	"HEAD", "OPTIONS", "CONNECT", "TRACE",
}

func (r *Registrar) RegisterCatchAll(path string, p RoutePolicy, handler gin.HandlerFunc, mw ...gin.HandlerFunc) {
	if handler == nil {
		panic(fmt.Sprintf("contract.Registrar.RegisterCatchAll: nil handler for %s", path))
	}
	if path != "" && !strings.HasPrefix(path, "/") {
		panic(fmt.Sprintf("contract.Registrar.RegisterCatchAll: path must start with '/', got %q", path))
	}

	p.Method = "*"
	p.Path = joinPath(r.pathPrefix, path)
	p.Service = r.service

	if r.out != nil {
		r.mu.Lock()
		*r.out = append(*r.out, p)
		r.mu.Unlock()
	} else {
		recordPolicy(p)
	}

	chain := append(append([]gin.HandlerFunc{}, mw...), handler)
	for _, m := range catchAllMethods {
		r.router.Handle(m, path, chain...)
	}
}

func joinPath(prefix, rel string) string {
	if rel == "" {
		if prefix == "" {
			return "/"
		}
		return prefix
	}
	if prefix == "" || prefix == "/" {
		return rel
	}
	if strings.HasSuffix(prefix, "/") && strings.HasPrefix(rel, "/") {
		return prefix + rel[1:]
	}
	if !strings.HasSuffix(prefix, "/") && !strings.HasPrefix(rel, "/") {
		return prefix + "/" + rel
	}
	return prefix + rel
}
