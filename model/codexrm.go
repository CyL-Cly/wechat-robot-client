package model

type CodexRMSettings struct {
	ID             int64  `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	Enabled        bool   `gorm:"column:enabled;not null;default:false" json:"enabled"`
	ServerURL      string `gorm:"column:server_url;type:varchar(255);not null;default:''" json:"server_url"`
	WorkspaceAlias string `gorm:"column:workspace_alias;type:varchar(128);not null;default:''" json:"workspace_alias"`
	ClientID       string `gorm:"column:client_id;type:varchar(128);not null;default:''" json:"-"`
	ClientToken    string `gorm:"column:client_token;type:varchar(512);not null;default:''" json:"-"`
	UpdatedAt      int64  `gorm:"column:updated_at;not null;default:0" json:"updated_at"`
}

func (CodexRMSettings) TableName() string { return "codexrm_settings" }

type CodexRMCommand struct {
	ID            int64  `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	Name          string `gorm:"column:name;type:varchar(64);not null;uniqueIndex" json:"name"`
	Help          string `gorm:"column:help;type:varchar(512);not null;default:''" json:"help"`
	HandlerType   string `gorm:"column:handler_type;type:varchar(16);not null" json:"handler_type"`
	Enabled       bool   `gorm:"column:enabled;not null;default:false" json:"enabled"`
	TimeoutSec    int    `gorm:"column:timeout_sec;not null;default:10" json:"timeout_sec"`
	MaxBytes      int    `gorm:"column:max_bytes;not null;default:4000" json:"max_bytes"`
	MinArgs       int    `gorm:"column:min_args;not null;default:0" json:"min_args"`
	MaxArgs       int    `gorm:"column:max_args;not null;default:0" json:"max_args"`
	Params        string `gorm:"column:params;type:text" json:"params"`
	WebURL        string `gorm:"column:web_url;type:varchar(512);not null;default:''" json:"web_url"`
	WebMethod     string `gorm:"column:web_method;type:varchar(8);not null;default:'GET'" json:"web_method"`
	WebHeaderName string `gorm:"column:web_header_name;type:varchar(64);not null;default:''" json:"web_header_name"`
	WebHeaderVal  string `gorm:"column:web_header_value;type:varchar(512);not null;default:''" json:"-"`
	ResponseField string `gorm:"column:response_field;type:varchar(128);not null;default:''" json:"response_field"`
	Status        string `gorm:"column:status;type:varchar(32);not null;default:'registered'" json:"status"`
}

func (CodexRMCommand) TableName() string { return "codexrm_commands" }

type CodexRMGrant struct {
	ID          int64  `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	WeChatID    string `gorm:"column:wechat_id;type:varchar(64);not null;uniqueIndex:idx_codexrm_grant" json:"wechat_id"`
	CommandName string `gorm:"column:command_name;type:varchar(64);not null;uniqueIndex:idx_codexrm_grant" json:"command_name"`
}

func (CodexRMGrant) TableName() string { return "codexrm_grants" }

type CodexRMAccess struct {
	CodexRMProfile `gorm:"embedded"`
	WeChatID       string `gorm:"column:wechat_id;primaryKey;type:varchar(64)" json:"wechat_id"`
	Enabled        bool   `gorm:"column:enabled;not null;default:false" json:"enabled"`
	Mode           string `gorm:"column:mode;type:varchar(16);not null;default:'text'" json:"mode"`
}

func (CodexRMAccess) TableName() string { return "codexrm_access" }

type CodexRMSession struct {
	WeChatID  string `gorm:"column:wechat_id;primaryKey;type:varchar(64)" json:"wechat_id"`
	ThreadID  string `gorm:"column:thread_id;type:varchar(128);not null;default:''" json:"thread_id"`
	TurnID    string `gorm:"column:turn_id;type:varchar(128);not null;default:''" json:"turn_id"`
	Status    string `gorm:"column:status;type:varchar(32);not null;default:'idle'" json:"status"`
	UpdatedAt int64  `gorm:"column:updated_at;not null;default:0" json:"updated_at"`
}

func (CodexRMSession) TableName() string { return "codexrm_sessions" }

type CodexRMReceipt struct {
	ID          int64  `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	MsgID       int64  `gorm:"column:msg_id;not null;uniqueIndex" json:"msg_id"`
	WeChatID    string `gorm:"column:wechat_id;type:varchar(64);not null" json:"wechat_id"`
	CommandName string `gorm:"column:command_name;type:varchar(64);not null;default:''" json:"command_name"`
	State       string `gorm:"column:state;type:varchar(32);not null" json:"state"`
	Reply       string `gorm:"column:reply;type:text" json:"-"`
	UpdatedAt   int64  `gorm:"column:updated_at;not null;default:0" json:"updated_at"`
}

func (CodexRMReceipt) TableName() string { return "codexrm_receipts" }
