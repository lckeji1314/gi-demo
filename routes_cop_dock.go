package main

import "github.com/go-chi/chi/v5"

// Registered only under /api/v1/sxdk; act selects the operation.
func registerCopDockEndpoints(router chi.Router) {
	handler := wrap(apiKeyWebAuthMiddleware(newCopPHPHandler()))
	router.Get("/api.php", handler)
	router.Post("/api.php", handler)
}
