//go:build ignore

package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type UpdateUserReq struct {
	Name  string `json:"name" binding:"required"`
	Age   string `json:"age" binding:"required"` // Breaking: doc says integer
	Email string `json:"email"`
}

type UserVO struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	AvatarID string `json:"avatarId"` // Warning: missing in doc
}

func SetupRoutes(r *gin.Engine) {
	v1 := r.Group("/api/v1")

	v1.GET("/users/:id", func(c *gin.Context) {
		_ = c.Param("id")
		var u UserVO
		c.JSON(http.StatusOK, u)
	})

	v1.POST("/users", func(c *gin.Context) {
		var req UpdateUserReq
		if err := c.ShouldBindJSON(&req); err != nil {
			return
		}
		var resp UserVO
		c.JSON(http.StatusOK, resp)
	})

	// Warning: exists in code, missing in OpenAPI spec
	v1.POST("/users/export", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
}
