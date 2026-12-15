package http

import (
	"net/http"
	"strconv"

	"billing-backend/internal/domain"
	"billing-backend/internal/middleware"

	"github.com/gin-gonic/gin"
)

type PerubahanLayananHandler struct {
	usecase domain.PerubahanLayananUsecase
}

func NewPerubahanLayananHandler(r *gin.RouterGroup, uc domain.PerubahanLayananUsecase, authMiddleware gin.HandlerFunc) {
	handler := &PerubahanLayananHandler{usecase: uc}

	group := r.Group("/perubahan_layanan")
	group.Use(authMiddleware)
	{
		group.GET("", middleware.PermissionMiddleware("view_langganan"), handler.Fetch)
		group.GET("/count", middleware.PermissionMiddleware("view_langganan"), handler.CountPending)
		group.GET("/:id", middleware.PermissionMiddleware("view_langganan"), handler.GetByID)
		group.POST("", middleware.PermissionMiddleware("edit_langganan"), handler.Create)
		group.POST("/:id/apply", middleware.PermissionMiddleware("edit_langganan"), handler.Apply)
		group.POST("/:id/cancel", middleware.PermissionMiddleware("edit_langganan"), handler.Cancel)
		group.DELETE("/:id", middleware.PermissionMiddleware("edit_langganan"), handler.Delete)
	}
}

func (h *PerubahanLayananHandler) Fetch(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "25"))

	filters := domain.PerubahanLayananFilterParams{
		Search: c.Query("search"),
		Status: c.Query("status"),
	}

	items, total, err := h.usecase.Fetch(c.Request.Context(), page, pageSize, filters)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":      items,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

func (h *PerubahanLayananHandler) CountPending(c *gin.Context) {
	total, err := h.usecase.CountPending(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"count": total})
}

func (h *PerubahanLayananHandler) GetByID(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid ID format"})
		return
	}
	item, err := h.usecase.GetByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *PerubahanLayananHandler) Create(c *gin.Context) {
	var req domain.PerubahanLayananRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item, err := h.usecase.Create(c.Request.Context(), &req, c.GetString("user_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, item)
}

func (h *PerubahanLayananHandler) Apply(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid ID format"})
		return
	}
	item, err := h.usecase.Apply(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *PerubahanLayananHandler) Cancel(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid ID format"})
		return
	}
	if err := h.usecase.Cancel(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Perubahan layanan dibatalkan"})
}

func (h *PerubahanLayananHandler) Delete(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid ID format"})
		return
	}
	if err := h.usecase.Delete(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Perubahan layanan dihapus"})
}
