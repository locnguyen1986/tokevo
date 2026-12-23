# tokevo-services/services/contract/serviceruntime: tests

## proxy_modify_response_test.go

### `TestNewReverseProxy_ModifyResponseRuns`

TestNewReverseProxy_ModifyResponseRuns proves that ProxyOptions's new ModifyResponse hook actually fires on the response path. The gateway depends on this to strip duplicate CORS headers from upstreams that have their own CORS middleware (a proxy in front of Core, for example) — without it, browsers see two Access-Control-Allow- Origin lines and refuse the response. The previous bare-proxy pattern shipped no such hook, which is what we're explicitly covering here.

### `TestNewReverseProxy_ModifyResponseNilIsNoop`

TestNewReverseProxy_ModifyResponseNilIsNoop confirms back-compat: callers that don't supply ModifyResponse get the same behaviour as before this field was added.

### `newFrontend`

newFrontend stands up a real httptest.Server so the proxy's streaming-mode dependency on http.CloseNotifier is satisfied — httptest.ResponseRecorder doesn't implement it (gin's response writer panics when proxy.ServeHTTP reaches FlushInterval=-1), so we need a live socket.

### `TestNewReverseProxy_ErrorHandlerOverride`

A caller that installs its own limits on a request is the only party that can translate the resulting failure into a status the client should see. Without this hook the default handler answered 502 to every transport failure, including a body that the CALLER's own ceiling rejected.

- `TargetURL:  "http://127.0.0.1:1",`: Unroutable target: the transport fails before any response.

## router_test.go

### `TestMountOpenAPI_MissingFile404`

- `if rr.Code != http.StatusNotFound {`: gin's File() handler returns 404 when the file is absent.
