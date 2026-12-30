package sos

import "github.com/gin-gonic/gin"

func (m *Module) RegisterRoutes(rg *gin.RouterGroup) {
	rg.POST("/sos", m.handler.CreateSOS)
	rg.GET("/sos", m.handler.ListSOS)
	rg.GET("/sos/:tracking_id", m.handler.GetSOSByTrackingID)
	rg.GET("/map/sos", m.handler.ListSOSMap)
}
