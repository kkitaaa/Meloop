package models

import "time"

const (
	OutboxStatusPending    = "PENDING"
	OutboxStatusProcessing = "PROCESSING"
	OutboxStatusPublished  = "PUBLISHED"
)

// OutboxEvent almacena eventos de dominio de forma transaccional para garantizar entrega eventual
type OutboxEvent struct {
	EventID       string     `json:"event_id" gorm:"column:id_evento;primaryKey;type:uuid"`
	Producer      string     `json:"producer" gorm:"column:productor;type:text;not null;default:post-service"`
	RoutingKey    string     `json:"routing_key" gorm:"column:routing_key;type:text;not null"`
	Payload       []byte     `json:"payload" gorm:"column:payload;type:jsonb;not null"`
	CreatedAt     time.Time  `json:"created_at" gorm:"column:fecha_creacion;autoCreateTime"`
	PublishedAt   *time.Time `json:"published_at,omitempty" gorm:"column:fecha_publicacion"`
	Attempts      int        `json:"attempts" gorm:"column:intentos;not null;default:0"`
	NextAttemptAt time.Time  `json:"next_attempt_at" gorm:"column:proximo_intento;not null;default:now()"`
	LastError     string     `json:"last_error,omitempty" gorm:"column:ultimo_error;type:text"`
	ID            string     `json:"-" gorm:"-"`
	AggregateType string     `json:"-" gorm:"-"`
	AggregateID   string     `json:"-" gorm:"-"`
	EventType     string     `json:"-" gorm:"-"`
	Status        string     `json:"-" gorm:"-"`
	NextRetryAt   time.Time  `json:"-" gorm:"-"`
}

func (OutboxEvent) TableName() string {
	return "event_outbox"
}
