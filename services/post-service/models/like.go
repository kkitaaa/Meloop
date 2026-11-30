package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Like struct {
	ID        string    `json:"id" gorm:"column:id_interaccion;primaryKey"`
	UserID    string    `json:"user_id" gorm:"column:id_usuario;not null"`
	PostID    string    `json:"post_id" gorm:"column:id_publicacion;not null"`
	Type      string    `json:"type" gorm:"column:tipo;default:like"`
	CreatedAt time.Time `json:"created_at" gorm:"column:fecha_creacion;autoCreateTime"`
}

// TableName define el nombre exacto de la tabla en PostgreSQL según el MER
func (Like) TableName() string {
	return "interaccion"
}

func (l *Like) BeforeCreate(tx *gorm.DB) error {
	if l.ID == "" {
		l.ID = uuid.NewString()
	}
	if l.Type == "" {
		l.Type = "like"
	}
	return nil
}
