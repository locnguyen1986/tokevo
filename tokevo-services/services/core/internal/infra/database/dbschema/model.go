package dbschema

import (
	"time"

	"gorm.io/datatypes"

	"tokevo/core/internal/infra/database"
)

func init() {
	database.RegisterSchemaForAutoMigrate(Model{})
}

type Model struct {
	ID           string         `gorm:"column:id;size:255;primaryKey"`
	Provider     string         `gorm:"column:provider;size:255;not null"`
	DisplayName  string         `gorm:"column:display_name;size:255;not null"`
	Family       string         `gorm:"column:family;size:255"`
	Capabilities datatypes.JSON `gorm:"column:capabilities;type:jsonb"`
	Active       *bool          `gorm:"column:active;not null;default:true"`
	CreatedAt    time.Time      `gorm:"column:created_at;not null"`
	UpdatedAt    time.Time      `gorm:"column:updated_at;not null"`
}

func (Model) TableName() string {
	return "models"
}
