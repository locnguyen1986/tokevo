package model

import "errors"

var (
	ErrNoEndpoints        = errors.New("no endpoints available")
	ErrNoHealthyEndpoints = errors.New("no healthy endpoints available")
)

type EndpointRouter interface {
	NextEndpoint(providerID string, endpoints EndpointList) (string, error)
}
