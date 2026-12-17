package notify

const (
	KindDingTalk = "dingtalk"

	KindFeishu = "feishu"

	KindWeCom = "wecom"

	KindWebhook = "webhook"

	KindTelegram = "telegram" // Telegram Bot API
	KindEmail    = "email"    // SMTP Email
)

const (
	EventFindingCreated       = "finding_created"
	EventFindingStatusChanged = "finding_status_changed"
)

const InitKind = KindDingTalk

var severityRank = map[string]int{
	"informational": 1,
	"low":           2,
	"medium":        3,
	"high":          4,
	"critical":      5,
}

func SeverityRank(severity string) int { return severityRank[severity] }

func SeverityLabel(severity string) string {
	switch severity {
	case "critical":
		return "🔴 Severe"
	case "high":
		return "🟠 High Risk"
	case "medium":
		return "🟡 Medium Risk"
	case "low":
		return "🔵 Low Risk"
	case "informational":
		return "🟢 Informational"
	default:
		return severity
	}
}

func StatusLabel(status string) string {
	switch status {
	case "pending":
		return "Pending"
	case "in_progress":
		return "Processing"
	case "confirmed":
		return "Confirmed"
	case "resolved":
		return "Processed"
	case "fixed":
		return "Resolved"
	case "false_positive":
		return "False positive"
	case "ignored":
		return "Ignore"
	case "duplicate":
		return "Duplicate"
	case "risk_accepted":
		return "Risk accepted"
	default:
		return status
	}
}

func AtLeast(severity, min string) bool {
	if min == "" {
		return true
	}
	return SeverityRank(severity) >= SeverityRank(min)
}
