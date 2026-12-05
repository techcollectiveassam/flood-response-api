package reliefrequest

import "github.com/gin-gonic/gin"

func (m *Module) RegisterRoutes(rg *gin.RouterGroup) {
	rg.POST("/relief-requests", m.handler.CreateReliefRequest)
	rg.GET("/relief-requests/:ref_id", m.handler.GetReliefRequestByRefID)
}
