package audit

import (
	"github.com/gin-gonic/gin"
	"net/http"
)

func routes() *gin.Engine {
	r := gin.New()
	r.POST("/accepted", func(c *gin.Context) {
		c.JSON(http.StatusAccepted, gin.H{"id": 1})
	})
	r.DELETE("/empty", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	r.GET("/items/:id", func(c *gin.Context) {
		id := c.Param("id")
		name := c.DefaultQuery("q", "all")
		c.JSON(200, gin.H{"id": id, "name": name, "again": c.Query("q"), "item": c.Param("id")})
	})
	r.GET("/found", func(c *gin.Context) {
		c.Redirect(302, "/search")
	})
	r.GET("/temp", func(c *gin.Context) {
		c.Redirect(http.StatusTemporaryRedirect, "/search")
	})
	r.GET("/permanent", func(c *gin.Context) {
		c.Redirect(http.StatusPermanentRedirect, "/search")
	})
	r.POST("/literal", func(c *gin.Context) {
		c.JSON(201, gin.H{"ok": true})
	})
	return r
}
