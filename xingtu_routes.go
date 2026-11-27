package main

import "github.com/go-chi/chi/v5"

func registerXingtuRoutes(r chi.Router) {
	r.Get("/projects", xtProjectsHandler)
	r.Get("/schools", xtSchoolsHandler)
	r.Get("/tracks", xtTracksHandler)
	r.Get("/settings", xtSettingsHandler)
	r.Post("/account/verify", xtVerifyHandler)
	r.Post("/order/quote", xtQuoteHandler)
	r.Post("/order/add", xtAddHandler)
	r.Get("/orders", xtOrdersHandler)
	r.Post("/order/sync", xtSyncHandler)
	r.Post("/order/edit/quote", xtEditQuoteHandler)
	r.Post("/order/edit", xtEditHandler)
	r.Post("/order/delete", xtDeleteHandler)
	r.Post("/activation/check", xtActivationCheckHandler)
	r.Post("/activation/confirm", xtActivationConfirmHandler)
	r.Get("/tickets", xtTicketsHandler)
	r.Get("/ticket/detail", xtTicketDetailHandler)
	r.Post("/ticket/add", xtTicketAddHandler)
	r.Post("/ticket/reply", xtTicketReplyHandler)
}
