package model

// CodexRMGroup is scoped to the robot's own database. Empty members means all current members.
type CodexRMProfile struct {
	Workspace string `gorm:"size:1024" json:"workspace"`
	Model     string `gorm:"size:128" json:"model"`
	Prompt    string `gorm:"type:text" json:"prompt"`
}

type CodexRMGroup struct {
	CodexRMProfile `gorm:"embedded"`
	Commands       []string `gorm:"serializer:json;type:text" json:"commands"`
	GroupID        string   `gorm:"primaryKey;size:64" json:"groupId"`
	Enabled        bool     `json:"enabled"`
	Trigger        string   `gorm:"size:16" json:"trigger"`
	Session        string   `gorm:"size:16" json:"session"`
	Mode           string   `gorm:"size:16" json:"mode"`
	Members        []string `gorm:"serializer:json;type:text" json:"members"`
	Admins         []string `gorm:"serializer:json;type:text" json:"admins"`
	Revision       string   `gorm:"size:32" json:"revision"`
}
