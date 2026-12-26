package main

import "github.com/gin-gonic/gin"

type Auth struct {
	Token string `header:"X-Token" binding:"required"`
}

func hdr(c *gin.Context) {
	var a Auth
	if err := c.BindHeader(&a); err != nil {
		return
	}
	c.String(200, "%s", a.Token)
}
func hdr2(c *gin.Context) {
	var a Auth
	if err := c.ShouldBindHeader(&a); err != nil {
		return
	}
	c.String(200, "%s", a.Token)
}
func direct(c *gin.Context) { c.String(200, "%s", c.GetHeader("X-Token")) }
func routes() *gin.Engine {
	r := gin.New()
	r.GET("/header", hdr)
	r.GET("/header2", hdr2)
	r.GET("/direct", direct)
	return r
}
