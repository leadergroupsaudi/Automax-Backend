package services

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/automax/backend/internal/config"
	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/automax/backend/internal/storage"
	"github.com/automax/backend/internal/utils"
	"github.com/automax/backend/pkg/constants"
	"github.com/automax/backend/pkg/i18n"
	pkgUtils "github.com/automax/backend/pkg/utils"
	"github.com/google/uuid"
)

type NotificationService struct {
	templateRepo repository.NotificationTemplateRepository
	logRepo      repository.NotificationLogRepository
	userRepo     repository.UserRepository

	storage *storage.MinIOStorage
	cfg     *config.Config

	amanaOnce sync.Once
	amana     SMSTemplateSender
}

// smsVariableOrder is the Amana Variables[] order: the template's variables column wins,
// else the {{placeholders}} of the body in order of appearance.
func smsVariableOrder(variablesColumn, body string) ([]string, string) {
	if names := ParseTemplateVariables(variablesColumn); len(names) > 0 {
		return names, "variables column"
	}
	return ExtractPlaceholders(body), "body placeholders"
}

// OTPSMSTemplateCode is the SMS template used for one-time passcodes. It is not created automatically:
// create it in Notification Templates with the Amana provider_template_id (without it, OTP SMS is refused).
// Variables: {{otp}} and {{validity_minutes}}, both filled by SendOTPSMS.
const OTPSMSTemplateCode = "OTP_SMS"

// OTPEmailTemplateCode is the email template used for one-time passcodes (password reset and login by email).
// Like OTP_SMS it is not created automatically: create it in Notification Templates (without it, the OTP email
// is refused). Variables: {{otp}} and {{validity_minutes}}, both filled by SendOTPEmail.
const OTPEmailTemplateCode = "OTP_EMAIL"

// SendOTPSMS sends a one-time passcode SMS from the OTP_SMS template through Amana.
// Shared by login OTP and password-reset OTP.
//
// validity is the real OTP expiry (the same value used to expire the code), so the minutes in the SMS
// always match it. It fills {{validity_minutes}} automatically.
func (s *NotificationService) SendOTPSMS(ctx context.Context, phone, otp string, validity time.Duration, sessionID *uuid.UUID) error {
	code := OTPSMSTemplateCode
	// Arabic request (Accept-Language: ar) sends the Arabic body of the OTP_SMS template;
	// anything else, or no language, sends the English body.
	language := SMSLanguageFromContext(ctx)
	session := "-"
	if sessionID != nil {
		session = sessionID.String()
	}
	minutes := OTPValidityMinutes(validity)
	log.Printf("[OTP] flow=send stage=sms_request session=%s phone=%s template=%s lang=%s validity_minutes=%s", session, pkgUtils.MaskContact(phone), code, language, minutes)
	res, err := s.SendNotification(ctx, "sms", &code, language, []string{phone}, nil, nil, "", "", map[string]string{"otp": otp, "validity_minutes": minutes}, nil, nil, sessionID)
	smsLogID := "-"
	if res != nil && res.SentLog != nil {
		smsLogID = res.SentLog.ID.String()
	}
	if err != nil {
		log.Printf("[OTP] flow=send stage=sms_result session=%s phone=%s FAILED sms_log_id=%s: %v", session, pkgUtils.MaskContact(phone), smsLogID, err)
		return err
	}
	log.Printf("[OTP] flow=send stage=sms_result session=%s phone=%s OK sms_log_id=%s (see the [SMS] lines with log_id=%s for the Amana request/response)", session, pkgUtils.MaskContact(phone), smsLogID, smsLogID)
	return nil
}

// SendOTPEmail sends a one-time passcode email from the OTP_EMAIL template. The subject and body come only
// from that template (language of the request); validity is the real OTP expiry, as for SendOTPSMS.
func (s *NotificationService) SendOTPEmail(ctx context.Context, email, otp string, validity time.Duration, sessionID *uuid.UUID) error {
	code := OTPEmailTemplateCode
	language := SMSLanguageFromContext(ctx) // reads the request language; not SMS-specific
	session := "-"
	if sessionID != nil {
		session = sessionID.String()
	}
	minutes := OTPValidityMinutes(validity)
	log.Printf("[OTP] flow=send stage=email_request session=%s to=%s template=%s lang=%s validity_minutes=%s", session, pkgUtils.MaskContact(email), code, language, minutes)
	res, err := s.SendNotification(ctx, "email", &code, language, []string{email}, nil, nil, "", "", map[string]string{"otp": otp, "validity_minutes": minutes}, nil, nil, sessionID)
	logID := "-"
	if res != nil && res.SentLog != nil {
		logID = res.SentLog.ID.String()
	}
	if err != nil {
		log.Printf("[OTP] flow=send stage=email_result session=%s to=%s FAILED notification_log_id=%s: %v", session, pkgUtils.MaskContact(email), logID, err)
		return err
	}
	log.Printf("[OTP] flow=send stage=email_result session=%s to=%s OK notification_log_id=%s", session, pkgUtils.MaskContact(email), logID)
	return nil
}

// OTPValidityMinutes turns the OTP expiry into whole minutes for the SMS text (60s -> "1").
// Rounded down so the SMS never promises more time than the code really has; never below 1.
func OTPValidityMinutes(validity time.Duration) string {
	minutes := int(validity / time.Minute)
	if minutes < 1 {
		minutes = 1
	}
	return strconv.Itoa(minutes)
}

// failSend records a message that cannot be sent (no template, or no Amana mapping for SMS) as a failed
// notification_logs row and returns the reason, so the problem is visible in the monitoring dashboard
// (Communication). OTP delivery failures are kept out of the Error Log because they are recorded here.
func (s *NotificationService) failSend(ctx context.Context, channel, provider string, templateCode *string, language string, to []string, sentBy *uuid.UUID, reason string) (*SendNotificationResult, error) {
	logID := uuid.New()
	tag := strings.ToUpper(channel)
	log.Printf("[%s] stage=reject log_id=%s template=%q code=%s: %s", tag, logID, deref(templateCode), models.FailureCodeTemplateNotConfigured, reason)

	recipients := make(models.RecipientArray, 0, len(to))
	for _, phone := range to {
		recipients = append(recipients, models.RecipientInfo{
			Email: phone, Channel: phone, Type: "to", Status: "failed",
			Error: reason, ErrorMessage: reason, FailureCode: models.FailureCodeTemplateNotConfigured,
		})
	}
	now := time.Now()
	row := &models.NotificationLog{
		ID: logID, Channel: channel, Direction: models.DirectionOutbound, Category: models.CategorySent,
		TemplateCode: deref(templateCode), Language: language, Recipients: recipients,
		Status: models.StatusFailed, Provider: provider,
		FailureCode: models.FailureCodeTemplateNotConfigured, ErrorMessage: reason,
		SentBy: sentBy, SentAt: &now, CreatedAt: now, UpdatedAt: &now,
	}
	if err := s.logRepo.Create(ctx, row); err != nil {
		log.Printf("[%s] stage=reject log_id=%s could not save failure log: %v", tag, logID, err)
		return nil, fmt.Errorf("%s", reason)
	}
	return &SendNotificationResult{SentLog: row}, fmt.Errorf("%s", reason)
}

// smsAudit is the Amana request/response detail persisted on the recipient row of notification_logs.
type smsAudit struct {
	TemplateID string
	Variables  []string
	Names      []string // variable names in the same order as Variables
	StatusCode int
	Response   string
}

// sendAmanaSMS validates and sends one template-based SMS through Amana.
// The audit is filled as far as the call got, also on failure.
func (s *NotificationService) sendAmanaSMS(ctx context.Context, phone, providerTemplateID string, varNames []string, variables map[string]string) (string, smsAudit, error) {
	tag := smsLogTag(ctx)
	audit := smsAudit{TemplateID: strings.TrimSpace(providerTemplateID)}
	templateID, err := strconv.Atoi(audit.TemplateID)
	if err != nil || templateID <= 0 {
		log.Printf("[SMS] provider=amana stage=validate FAILED %s invalid provider_template_id %q: must be a positive number", tag, providerTemplateID)
		return "", audit, fmt.Errorf("invalid SMS provider_template_id %q: must be a positive number", providerTemplateID)
	}
	mobile := pkgUtils.NationalMobile(phone)
	if strings.Trim(mobile, "0123456789") != "" || len(strings.TrimLeft(mobile, "0")) < 8 {
		log.Printf("[SMS] provider=amana stage=validate FAILED %s invalid mobile number to=%s template_id=%d", tag, pkgUtils.MaskContact(phone), templateID)
		return "", audit, fmt.Errorf("invalid mobile number %q", pkgUtils.MaskContact(phone))
	}
	values, err := BuildAmanaVariables(varNames, variables)
	if err != nil {
		log.Printf("[SMS] provider=amana stage=validate FAILED %s to=%s template_id=%d variable build failed (expected %v): %v", tag, pkgUtils.MaskContact(mobile), templateID, varNames, err)
		return "", audit, err
	}
	audit.Variables = values
	audit.Names = append([]string(nil), varNames...)
	log.Printf("[SMS] provider=amana stage=validate OK %s to=%s template_id=%d variable_order=%v", tag, pkgUtils.MaskContact(mobile), templateID, varNames)
	s.amanaOnce.Do(func() { s.amana = NewAmanaSMSSender(s.cfg.MOMRA) })
	res, err := s.amana.SendSMSByTemplateIDDetailed(ctx, mobile, templateID, values)
	if res != nil {
		audit.StatusCode, audit.Response = res.StatusCode, res.Response
		return res.MessageID, audit, err
	}
	return "", audit, err
}

type SendNotificationResult struct {
	SentLog     *models.NotificationLog
	InboxLogIDs []uuid.UUID // IDs of inbox copies created for internal recipients
}

// ClassifyFailureCode maps a raw provider/SDK error into one of the normalized
// models.FailureCode* reason codes, so failures can be filtered/reported on
// independent of each provider's specific error wording.
func ClassifyFailureCode(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "invalid") && (strings.Contains(msg, "recipient") || strings.Contains(msg, "number") || strings.Contains(msg, "email") || strings.Contains(msg, "address") || strings.Contains(msg, "phone")):
		return models.FailureCodeInvalidRecipient
	case strings.Contains(msg, "timeout") || strings.Contains(msg, "timed out") || strings.Contains(msg, "deadline exceeded"):
		return models.FailureCodeTimeout
	case strings.Contains(msg, "unauthorized") || strings.Contains(msg, "authentication") || strings.Contains(msg, "forbidden") || strings.Contains(msg, "401") || strings.Contains(msg, "403"):
		return models.FailureCodeAuthError
	case strings.Contains(msg, "rejected") || strings.Contains(msg, "blocked") || strings.Contains(msg, "spam") || strings.Contains(msg, "denied"):
		return models.FailureCodeProviderRejected
	case strings.Contains(msg, "connection") || strings.Contains(msg, "network") || strings.Contains(msg, "dial") || strings.Contains(msg, "eof"):
		return models.FailureCodeNetworkError
	default:
		return models.FailureCodeUnknown
	}
}

func NewNotificationService(
	templateRepo repository.NotificationTemplateRepository,
	logRepo repository.NotificationLogRepository, userRepo repository.UserRepository, storage *storage.MinIOStorage,
	cfg *config.Config,
) *NotificationService {
	return &NotificationService{
		templateRepo: templateRepo,
		logRepo:      logRepo,
		userRepo:     userRepo,
		storage:      storage,
		cfg:          cfg,
	}
}

func (s *NotificationService) SendNotification(ctx context.Context, channel string, templateCode *string, language string, to []string, cc []string, bcc []string, subject string, body string, variables map[string]string, attachments []models.AttachmentData, sentBy *uuid.UUID, sessionID *uuid.UUID) (*SendNotificationResult, error) {
	// REQUIRED: at least one recipient
	if len(to) == 0 && len(cc) == 0 && len(bcc) == 0 {
		return nil, fmt.Errorf("at least one recipient (to, cc, or bcc) is required")
	}

	if channel == "sms" || channel == "whatsapp" {
		// Normalize into a copy so the caller's slice is never mutated.
		normalized := make([]string, len(to))
		for i, phone := range to {
			normalized[i] = pkgUtils.NormalizeMobile(phone, s.cfg.CountryCode)
		}
		to = normalized
	}
	tplCodeForLog := deref(templateCode)

	// SMS is template-only (Amana): a template code is required.
	if channel == "sms" && strings.TrimSpace(tplCodeForLog) == "" {
		return s.failSend(ctx, "sms", "amana", templateCode, language, to, sentBy, "SMS requires a template with an Amana provider_template_id; free-text SMS is not supported")
	}

	// When a template code is provided the template itself supplies subject/body,
	// so the caller is allowed to pass empty strings for both.
	if (templateCode == nil || *templateCode == "") &&
		strings.TrimSpace(subject) == "" && strings.TrimSpace(body) == "" {
		return nil, fmt.Errorf("either subject or body must be provided")
	}

	// Amana TemplateID and ordered variable names of the SMS template (set below, SMS only).
	var smsProviderTplID string
	var smsVarNames []string

	//TEMPLATE LOGIC
	if templateCode != nil && *templateCode != "" {

		tpl, err := s.templateRepo.FindByCode(ctx, *templateCode, channel)
		if err != nil {
			if channel == "sms" {
				return s.failSend(ctx, "sms", "amana", templateCode, language, to, sentBy, fmt.Sprintf("SMS template %q not found", *templateCode))
			}
			// Other channels: fall through and use the provided subject/body as-is.
			log.Printf("[NotificationService] template '%s' not found for channel '%s', using fallback content: %v", *templateCode, channel, err)
		} else {
			// Use whichever body is set. When the requested language has content, prefer it;
			// otherwise use whichever variant is non-empty so the template always sends.
			var tplBody, tplSubject string
			tplLang := "ar"
			if language == "ar" && tpl.BodyAR != "" {
				tplBody = tpl.BodyAR
				tplSubject = tpl.SubjectAR
			} else if language != "ar" && tpl.BodyEN != "" {
				tplBody = tpl.BodyEN
				tplSubject = tpl.SubjectEN
				tplLang = "en"
			} else if tpl.BodyEN != "" {
				tplBody = tpl.BodyEN
				tplSubject = tpl.SubjectEN
				tplLang = "en"
			} else if tpl.BodyAR != "" {
				tplBody = tpl.BodyAR
				tplSubject = tpl.SubjectAR
			} else {
				log.Printf("[NotificationService] Template '%s': both EN and AR bodies are empty", *templateCode)
			}

			if channel == "sms" {
				smsProviderTplID = strings.TrimSpace(tpl.ProviderTemplateID)
				if smsProviderTplID == "" {
					return s.failSend(ctx, "sms", "amana", templateCode, language, to, sentBy, fmt.Sprintf("SMS template %q has no Amana provider_template_id configured", *templateCode))
				}
				smsVarNames, _ = smsVariableOrder(tpl.Variables, tplBody)
				log.Printf("[SMS] stage=route template=%q → amana provider_template_id=%s variable_order=%v", *templateCode, smsProviderTplID, smsVarNames)
			}

			// Fill in the template's default values (set in the UI) for anything the code did not supply.
			variables = ApplyVariableDefaults(variables, tpl.VariableDefaults)

			// The citizen report link follows the language of the template body actually used
			// (not the action's language setting, which may differ when a body is missing).
			if (channel == "sms" || channel == "email") && variables != nil {
				LocalizeReportVars(variables, tplLang)
			}

			if len(variables) > 0 {
				log.Printf("[NotificationService] Rendering template '%s' (channel=%s) with %d variable(s)", *templateCode, channel, len(variables))
				if tplBody != "" {
					body, _ = RenderTemplate(tplBody, variables)
				}
				if tplSubject != "" {
					subject, _ = RenderTemplate(tplSubject, variables)
				}
			} else {
				log.Printf("[NotificationService] Rendering template '%s' (channel=%s) with NO variables — placeholders will not be substituted", *templateCode, channel)
				if tplBody != "" {
					body = tplBody
				}
				if tplSubject != "" {
					subject = tplSubject
				}
			}
		}

	} else {
		// No template → render provided body/subject if variables exist
		if len(variables) > 0 {
			if body != "" {
				body, _ = RenderTemplate(body, variables)
			}
			if subject != "" {
				subject, _ = RenderTemplate(subject, variables)
			}
		}
	}

	// Never send an email with nothing in it (the template was not found, is inactive, or is empty).
	if channel == "email" && strings.TrimSpace(subject) == "" && strings.TrimSpace(body) == "" {
		return s.failSend(ctx, "email", "smtp", templateCode, language, to, sentBy,
			fmt.Sprintf("email has no subject or body: template %q was not found, is inactive or is empty", tplCodeForLog))
	}

	status := "sent"
	provider := channel
	fromPhone := ""
	var recipientStatuses models.RecipientArray
	var attachmentInfo models.AttachmentArray
	var sendLogID uuid.UUID // set for SMS sends; reused as the notification_logs row id

	allRecipients := append(append([]string{}, to...), cc...)
	allRecipients = append(allRecipients, bcc...)

	for _, att := range attachments {

		// Upload to MinIO using bytes. Prefix with AttachmentID so concurrent
		// attachments with the same display filename (e.g. same-day SLA
		// reports for different recipients) don't overwrite each other at
		// the same object key.
		uniqueStorageName := fmt.Sprintf("%s_%s", att.AttachmentID.String(), att.Filename)
		objectName, err := storage.Storage.UploadBytes(
			ctx,
			att.Data,
			uniqueStorageName,
			att.ContentType,
			"sla_breach-notifications",
		)
		if err != nil {
			return nil, fmt.Errorf("failed to upload attachment: %w", err)
		}

		attachmentInfo = append(attachmentInfo, models.AttachmentInfo{
			ID:          att.AttachmentID.String(),
			Filename:    att.Filename,
			ContentType: att.ContentType,
			Size:        int64(len(att.Data)),
			URL:         "/api/v1/attachments/" + att.AttachmentID.String(),
			PreviewURL:  "/api/v1/attachments/" + att.AttachmentID.String() + "/preview",
			StoragePath: objectName,
		})
	}

	switch channel {
	case "email":
		_, err := utils.SendSMTPWithCCBCC(ctx, to, cc, bcc, subject, body, attachments)
		if err != nil {

			status = "failed"

			for _, r := range allRecipients {
				recipientStatuses = append(recipientStatuses, models.RecipientInfo{
					Email:       r,
					Channel:     r,
					Type:        utils.GetRecipientType(r, to, cc, bcc),
					Status:      "failed",
					Error:       err.Error(),
					FailureCode: ClassifyFailureCode(err),
				})
			}

		} else {

			// Success case
			for _, r := range allRecipients {
				recipientStatuses = append(recipientStatuses, models.RecipientInfo{
					Email:   r,
					Channel: r,
					Type:    utils.GetRecipientType(r, to, cc, bcc),
					Status:  "success",
				})
			}

		}

		provider = "smtp"
	case "sms":
		if sentBy != nil {
			if senderUser, err := s.userRepo.FindByID(ctx, *sentBy); err == nil && senderUser != nil {
				fromPhone = senderUser.Phone
			}
		}
		provider = "amana"
		// Correlation id: becomes the notification_logs row id, so every [SMS] line ties to that row.
		sendLogID = uuid.New()
		ctx = withSMSLogID(ctx, sendLogID)
		log.Printf("[SMS] stage=start log_id=%s template=%q recipients=%d lang=%s", sendLogID, tplCodeForLog, len(to), language)
		// Full SMS text as rendered from our template (Amana builds the delivered text from its own copy of the template).
		log.Printf("[SMS] stage=message log_id=%s template=%q lang=%s provider_template_id=%s text=%q", sendLogID, tplCodeForLog, language, smsProviderTplID, body)
		for _, phone := range to {
			sid, audit, err := s.sendAmanaSMS(ctx, phone, smsProviderTplID, smsVarNames, variables)
			info := models.RecipientInfo{
				Email: phone, Channel: phone, Type: "to", Status: "success", ProviderMessageID: sid,
				ProviderTemplateID: audit.TemplateID, ProviderVariables: audit.Variables, ProviderVariableNames: audit.Names,
				ProviderStatusCode: audit.StatusCode, ProviderResponse: audit.Response,
			}
			if err != nil {
				status = "failed"
				info.Status, info.Error, info.FailureCode = "failed", err.Error(), ClassifyFailureCode(err)
				log.Printf("[SMS] stage=done FAILED log_id=%s template=%q to=%s code=%s: %v", sendLogID, tplCodeForLog, pkgUtils.MaskContact(phone), info.FailureCode, err)
			} else {
				log.Printf("[SMS] stage=done SENT log_id=%s template=%q to=%s message_id=%q", sendLogID, tplCodeForLog, pkgUtils.MaskContact(phone), sid)
			}
			recipientStatuses = append(recipientStatuses, info)
		}
	case "whatsapp":
		status = "sent"
		for _, phone := range to {
			messageID, err := utils.SendOTPWithMetaTemplate(ctx, phone, body)
			if err != nil {
				status = "failed"
				recipientStatuses = append(recipientStatuses, models.RecipientInfo{
					Channel:      phone,
					Type:         "to",
					Status:       "failed",
					Error:        err.Error(),
					ErrorMessage: err.Error(),
					FailureCode:  ClassifyFailureCode(err),
				})

			} else {
				recipientStatuses = append(recipientStatuses, models.RecipientInfo{
					Channel:           phone,
					Type:              "to",
					Status:            "success",
					ProviderMessageID: messageID,
				})
			}
		}

		provider = "meta"

	case "notification":
		// In-app only — no external delivery. Recipients must be internal user emails.
		status = "sent"
		provider = "in-app"
		for _, recipient := range to {
			recipientStatuses = append(recipientStatuses, models.RecipientInfo{
				Channel: recipient,
				Type:    "to",
				Status:  "success",
			})
		}

	default:
		return nil, fmt.Errorf("unsupported channel: %s", channel)
	}

	// Top-level failure code/message mirror the first failed recipient's
	// normalized reason and raw error, so a failed log can be filtered/reported
	// on without inspecting each recipient individually.
	var failureCode, topLevelErrorMessage string
	if status == "failed" {
		for _, r := range recipientStatuses {
			if r.Status != "failed" {
				continue
			}
			if failureCode == "" && r.FailureCode != "" {
				failureCode = r.FailureCode
			}
			if topLevelErrorMessage == "" {
				if r.ErrorMessage != "" {
					topLevelErrorMessage = r.ErrorMessage
				} else if r.Error != "" {
					topLevelErrorMessage = r.Error
				}
			}
			if failureCode != "" && topLevelErrorMessage != "" {
				break
			}
		}
	}

	now := time.Now()
	sentLogID := uuid.New()
	if sendLogID != uuid.Nil {
		sentLogID = sendLogID
	}
	sentLog := &models.NotificationLog{
		ID:           sentLogID,
		Channel:      channel,
		Direction:    models.DirectionOutbound,
		Category:     models.CategorySent,
		TemplateCode: deref(templateCode),
		Language:     language,
		Recipients:   recipientStatuses,
		CC:           cc,
		BCC:          bcc,
		From:         fromPhone,
		Subject:      subject,
		Body:         body,
		OTPSessionID: sessionID,
		OTPVerified:  false,
		Status:       status,
		Provider:     provider,
		FailureCode:  failureCode,
		ErrorMessage: topLevelErrorMessage,
		Attachments:  attachmentInfo,
		SentBy:       sentBy,
		SentAt:       &now,
		CreatedAt:    now,
		UpdatedAt:    &now,
	}

	if err := s.logRepo.Create(ctx, sentLog); err != nil {
		log.Printf("[NotificationService] failed to persist notification log (channel=%s template=%q status=%s): %v", channel, tplCodeForLog, status, err)
		if status == "failed" {
			// Delivery already failed; surface that rather than a secondary DB error.
			return nil, fmt.Errorf("%s (%s): %w", i18n.T(ctx, "notification_delivery_failed"), topLevelErrorMessage, err)
		}
		return nil, fmt.Errorf("notification sent but log could not be saved: %w", err)
	}

	// Always create inbox logs for internal recipients, even if delivery failed. This ensures escalation and system notifications always appear in the recipient's inbox.
	var inboxLogIDs []uuid.UUID
	for _, recipient := range to {

		// Look up the system user by email (email channel) or phone (sms whatsapp channel)
		var user *models.User
		var userErr error
		if channel == "sms" || channel == "whatsapp" {
			user, userErr = s.userRepo.FindByMobile(ctx, recipient)
		} else {
			user, userErr = s.userRepo.FindByEmail(ctx, recipient)
		}
		if userErr != nil || user == nil {
			continue // Skip external/unknown recipients
		}

		inboxLog := &models.NotificationLog{
			ID:           uuid.New(),
			Channel:      channel,
			Direction:    models.DirectionInbound,
			Category:     models.CategoryInbox,
			TemplateCode: deref(templateCode),
			Language:     language,
			Recipients:   recipientStatuses,
			Subject:      subject,
			Body:         body,
			Status:       status,
			Provider:     provider,
			FailureCode:  failureCode,
			ErrorMessage: topLevelErrorMessage,
			Attachments:  attachmentInfo,
			SentBy:       sentBy,
			ReceivedBy:   &user.ID, // this makes it appear in inbox
			CreatedAt:    now,
			UpdatedAt:    &now,
		}

		if err := s.logRepo.Create(ctx, inboxLog); err != nil {
			log.Printf("[NotificationService] failed to create inbox log for user=%s (channel=%s template=%q): %v", user.ID, channel, tplCodeForLog, err)
		} else {
			inboxLogIDs = append(inboxLogIDs, inboxLog.ID)
		}
	}

	if status == "failed" {
		// Still return the result alongside the error: the log row above was already
		// persisted with status "failed", and callers that want to tag it (e.g. with
		// an incident_id for the communication history) need SentLog.ID even on failure.
		// Existing callers that only check `err != nil` before returning are unaffected.
		return &SendNotificationResult{
			SentLog:     sentLog,
			InboxLogIDs: inboxLogIDs,
		}, fmt.Errorf("%s (channel=%s code=%s): %s", i18n.T(ctx, "notification_delivery_failed"), channel, failureCode, topLevelErrorMessage)
	}

	log.Printf("[NotificationService] delivered channel=%s template=%q provider=%s recipients=%d log_id=%s", channel, tplCodeForLog, provider, len(recipientStatuses), sentLog.ID)
	return &SendNotificationResult{
		SentLog:     sentLog,
		InboxLogIDs: inboxLogIDs,
	}, nil
}

// SMSLanguageFromContext returns the language ("en" or "ar") of the user who triggered the
// request, taken from the Accept-Language header stored in ctx by the validation middleware.
// Anything other than "ar" (or a missing value) is treated as "en".
func SMSLanguageFromContext(ctx context.Context) string {
	if lang, _ := ctx.Value(constants.ContextKeys.ACCEPT_LANGUAGE).(string); lang == "ar" {
		return "ar"
	}
	return "en"
}

// SendSMSTemplate sends one template-based SMS (no hardcoded body) and tags the resulting
// log with incidentID when given. The error carries the reason (template missing, empty body,
// provider failure) so callers only need to log it. Safe to call on a nil receiver.
func (s *NotificationService) SendSMSTemplate(ctx context.Context, code, language, phone string, vars map[string]string, sentBy, incidentID *uuid.UUID) error {
	if s == nil {
		return fmt.Errorf("notification service unavailable: SMS template %q not sent", code)
	}
	if strings.TrimSpace(code) == "" {
		return fmt.Errorf("SMS template code is empty")
	}
	if strings.TrimSpace(phone) == "" {
		log.Printf("[SMS] stage=skip template=%q no recipient phone — SMS not sent, no log row", code)
		return fmt.Errorf("no recipient phone for SMS template %q", code)
	}
	if language == "" {
		language = "en"
	}
	result, err := s.SendNotification(ctx, "sms", &code, language, []string{phone}, nil, nil, "", "", vars, nil, sentBy, nil)
	if incidentID != nil && result != nil && result.SentLog != nil {
		if tagErr := s.SetIncidentIDOnLogs(ctx, []uuid.UUID{result.SentLog.ID}, *incidentID); tagErr != nil {
			log.Printf("[SMS] stage=tag template=%q could not tag log %s with incident %s: %v", code, result.SentLog.ID, incidentID, tagErr)
		}
	}
	if err != nil {
		log.Printf("[SMS] stage=caller FAILED template=%q to=%s lang=%s: %v", code, pkgUtils.MaskContact(phone), language, err)
		return err
	}
	return nil
}

func deref(s *string) string {
	if s != nil {
		return *s
	}
	return ""
}

// GetNotificationStats returns per-user message counts merged across sent and received.
func (s *NotificationService) GetNotificationStats(ctx context.Context, channel string, sentBy *uuid.UUID, receivedBy *uuid.UUID) (*models.NotificationStatsData, error) {
	sentByRows, err := s.logRepo.GetStatsBySentBy(ctx, channel, sentBy, receivedBy)
	if err != nil {
		return nil, err
	}

	receivedByRows, err := s.logRepo.GetStatsByReceivedBy(ctx, channel, sentBy, receivedBy)
	if err != nil {
		return nil, err
	}

	// Merge sent and received counts per user.
	type merged struct {
		Total  int64
		Sent   int64
		Failed int64
		Inbox  int64
		Draft  int64
		Outbox int64
		Trash  int64
		Spam   int64
	}
	statsMap := make(map[uuid.UUID]*merged)

	for _, r := range sentByRows {
		m := statsMap[r.UserID]
		if m == nil {
			m = &merged{}
			statsMap[r.UserID] = m
		}
		m.Total += r.Total
		m.Sent += r.Sent
		m.Failed += r.Failed
		m.Draft += r.Draft
		m.Outbox += r.Outbox
		m.Trash += r.Trash
		m.Spam += r.Spam
	}

	for _, r := range receivedByRows {
		m := statsMap[r.UserID]
		if m == nil {
			m = &merged{}
			statsMap[r.UserID] = m
		}
		m.Total += r.Total
		m.Inbox += r.Inbox
		m.Trash += r.Trash
		m.Spam += r.Spam
	}

	// Bulk-fetch user details.
	userIDs := make([]uuid.UUID, 0, len(statsMap))
	for id := range statsMap {
		userIDs = append(userIDs, id)
	}
	userMap := make(map[uuid.UUID]*models.UserResponse)
	if len(userIDs) > 0 {
		if users, err := s.userRepo.FindByIDs(ctx, userIDs); err == nil {
			for i := range users {
				resp := models.ToUserResponse(&users[i])
				userMap[users[i].ID] = &resp
			}
		}
	}

	entries := make([]models.NotificationUserStatsEntry, 0, len(statsMap))
	for userID, m := range statsMap {
		entry := models.NotificationUserStatsEntry{
			UserID: userID.String(),
			Counts: models.NotificationUserCounts{
				Total:  m.Total,
				Sent:   m.Sent,
				Failed: m.Failed,
				Inbox:  m.Inbox,
				Draft:  m.Draft,
				Outbox: m.Outbox,
				Trash:  m.Trash,
				Spam:   m.Spam,
			},
		}
		if u := userMap[userID]; u != nil {
			entry.Name = u.FirstName + " " + u.LastName
			entry.Email = u.Email
		}
		entries = append(entries, entry)
	}

	return &models.NotificationStatsData{
		Channel: channel,
		Users:   entries,
	}, nil
}

// GetNotificationStatsByUser returns merged sent+received counts for a single user.
func (s *NotificationService) GetNotificationStatsByUser(ctx context.Context, channel string, userID uuid.UUID) (*models.NotificationStatsResponse, error) {
	row, err := s.logRepo.GetUserNotificationStats(ctx, channel, userID)
	if err != nil {
		return nil, err
	}

	counts := models.NotificationUserCounts{
		Total:  row.Total,
		Sent:   row.Sent,
		Failed: row.Failed,
		Inbox:  row.Inbox,
		Draft:  row.Draft,
		Outbox: row.Outbox,
		Trash:  row.Trash,
		Spam:   row.Spam,
	}

	return &models.NotificationStatsResponse{
		Channel: channel,
		Counts:  counts,
	}, nil
}

// ListNotifications retrieves notifications with filtering and search
func (s *NotificationService) ListNotifications(ctx context.Context, filter *models.NotificationLogFilter) ([]models.NotificationLogResponse, int64, error) {
	logs, total, err := s.logRepo.List(ctx, filter)
	if err != nil {
		return nil, 0, err
	}

	responses := make([]models.NotificationLogResponse, len(logs))
	for i, log := range logs {
		responses[i] = models.ToNotificationLogResponse(&log)
	}

	return responses, total, nil
}

// ListMonitoring retrieves notifications for the admin-wide Notification
// Monitoring Dashboard: filterable by channel, recipient, status, failure
// code, source module, and date range — not scoped to any single user.
func (s *NotificationService) ListMonitoring(ctx context.Context, filter *models.NotificationMonitoringFilter) ([]models.NotificationLogResponse, int64, error) {
	logs, total, err := s.logRepo.ListForMonitoring(ctx, filter)
	if err != nil {
		return nil, 0, err
	}

	responses := make([]models.NotificationLogResponse, len(logs))
	for i, log := range logs {
		responses[i] = models.ToNotificationLogResponse(&log)
	}

	return responses, total, nil
}

// UpdateDeliveryStatusByProviderMessageID applies a delivery-status update
// (queued/delivered/read/expired/undeliverable/failed) reported by a provider
// webhook (Twilio status callback, Meta WhatsApp status webhook) to the
// recipient matching the given provider message ID.
func (s *NotificationService) UpdateDeliveryStatusByProviderMessageID(ctx context.Context, providerMessageID, status, failureCode, errorMessage string) error {
	notifLog, err := s.logRepo.FindByRecipientProviderMessageID(ctx, providerMessageID)
	if err != nil {
		return err
	}
	return s.logRepo.UpdateRecipientDeliveryStatus(ctx, notifLog.ID, providerMessageID, status, failureCode, errorMessage)
}

// ResendNotification re-sends a previously failed/undeliverable notification
// using its already-stored subject/body/recipients, and returns the newly
// created log alongside a reference to the original one. Only failed-state
// notifications may be resent — there is no automatic retry, this is always
// an explicit user action.
func (s *NotificationService) ResendNotification(ctx context.Context, id uuid.UUID, resentBy *uuid.UUID) (*models.NotificationLogResponse, error) {
	original, err := s.logRepo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}

	resendableStatuses := map[string]bool{
		models.StatusFailed:        true,
		models.StatusUndeliverable: true,
		models.StatusExpired:       true,
	}
	if !resendableStatuses[original.Status] {
		return nil, fmt.Errorf("only failed, undeliverable, or expired notifications can be resent (current status: %s)", original.Status)
	}

	// An OTP must not be re-sent (it may be stale): the user requests a new code instead.
	if original.OTPSessionID != nil || strings.EqualFold(original.TemplateCode, OTPSMSTemplateCode) || strings.EqualFold(original.TemplateCode, OTPEmailTemplateCode) {
		return nil, fmt.Errorf("OTP messages cannot be resent: request a new code")
	}

	var to, cc, bcc []string
	for _, r := range original.Recipients {
		recipient := r.Channel
		if recipient == "" {
			recipient = r.Email
		}
		switch r.Type {
		case "cc":
			cc = append(cc, recipient)
		case "bcc":
			bcc = append(bcc, recipient)
		default:
			to = append(to, recipient)
		}
	}

	// Mirrors SendNotification's existing error contract (used by the /send
	// endpoint): a delivery failure returns both a non-nil result (already
	// persisted as a new log row) and a non-nil error. Callers that only
	// check `err != nil` are unaffected; ResendNotification propagates the
	// error the same way Send does today.
	// SMS is template-only: re-send through the original template with the variable values stored on the log.
	var templateCode *string
	var resendVars map[string]string
	if original.Channel == "sms" {
		var err error
		if templateCode, resendVars, err = s.smsResendInput(ctx, original); err != nil {
			return nil, err
		}
	}
	result, sendErr := s.SendNotification(ctx, original.Channel, templateCode, original.Language, to, cc, bcc, original.Subject, original.Body, resendVars, nil, resentBy, nil)
	if sendErr != nil {
		return nil, sendErr
	}

	response := models.ToNotificationLogResponse(result.SentLog)
	return &response, nil
}

// smsResendInput returns the template code and named variables needed to re-send a logged SMS,
// rebuilt from the values stored in provider_variables (in the template's variable order).
func (s *NotificationService) smsResendInput(ctx context.Context, original *models.NotificationLog) (*string, map[string]string, error) {
	if original.TemplateCode == "" {
		return nil, nil, fmt.Errorf("SMS cannot be resent: the original has no template code")
	}
	if original.TemplateCode == OTPSMSTemplateCode {
		return nil, nil, fmt.Errorf("SMS cannot be resent: one-time passcodes are not stored and must be re-requested")
	}
	var stored, storedNames []string
	for _, r := range original.Recipients {
		if len(r.ProviderVariables) > 0 {
			stored, storedNames = r.ProviderVariables, r.ProviderVariableNames
			break
		}
	}
	// Rebuild from the names saved at send time. Positional matching against the CURRENT template
	// order could swap values if the template's variables were reordered since, so rows without
	// saved names (sent before this was recorded) are refused rather than guessed.
	if len(storedNames) == 0 || len(storedNames) != len(stored) {
		return nil, nil, fmt.Errorf("SMS cannot be resent: the original has no saved variable names (re-trigger it from the source action)")
	}
	vars := make(map[string]string, len(storedNames))
	for i, n := range storedNames {
		vars[n] = stored[i]
	}
	code := original.TemplateCode
	return &code, vars, nil
}

// GetNotification retrieves a single notification by ID
func (s *NotificationService) GetNotification(ctx context.Context, id uuid.UUID) (*models.NotificationLogResponse, error) {
	log, err := s.logRepo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}

	response := models.ToNotificationLogResponse(log)
	return &response, nil
}

// FindNotificationByAttachmentID finds a notification and attachment by attachment ID
func (s *NotificationService) FindNotificationByAttachmentID(ctx context.Context, attachmentID string) (*models.NotificationLog, *models.AttachmentInfo, error) {
	// Get all notifications that have attachments (this is a simple implementation)
	// For better performance, consider adding an index on attachments JSONB field
	notifications, err := s.logRepo.FindByAttachmentID(ctx, attachmentID)
	if err != nil {
		return nil, nil, fmt.Errorf("attachment not found: %v", err)
	}

	// Find the specific attachment within the notification
	for _, notification := range notifications {
		for _, att := range notification.Attachments {
			if att.ID == attachmentID {
				return notification, &att, nil
			}
		}
	}

	return nil, nil, fmt.Errorf("attachment not found")
}

// DeleteNotification soft deletes a notification (moves to trash)
func (s *NotificationService) DeleteNotification(ctx context.Context, id uuid.UUID) error {
	// Move to trash instead of hard delete
	return s.logRepo.MoveToCategory(ctx, id, models.CategoryTrash)
}

// PermanentDelete permanently deletes a notification
func (s *NotificationService) PermanentDelete(ctx context.Context, id uuid.UUID) error {
	return s.logRepo.Delete(ctx, id)
}

// CreateDraft creates a draft email
func (s *NotificationService) CreateDraft(ctx context.Context, req *models.CreateDraftRequest, createdBy uuid.UUID) (*models.NotificationLogResponse, error) {
	// Build recipients array for draft
	var recipients models.RecipientArray
	for _, email := range req.To {
		recipients = append(recipients, models.RecipientInfo{
			Channel: email,
			Type:    "to",
			Status:  "draft",
		})
	}

	// Convert attachments
	var attachmentInfo models.AttachmentArray
	for _, att := range req.Attachments {
		attachmentInfo = append(attachmentInfo, models.AttachmentInfo{
			Filename:    att.Filename,
			ContentType: att.ContentType,
			Size:        int64(len(att.Data)),
		})
	}

	now := time.Now()
	draft := &models.NotificationLog{
		ID:          uuid.New(),
		Channel:     req.Channel,
		Direction:   models.DirectionOutbound,
		Category:    models.CategoryDraft,
		Recipients:  recipients,
		CC:          req.CC,
		BCC:         req.BCC,
		Subject:     req.Subject,
		Body:        req.Body,
		BodyHTML:    req.BodyHTML,
		Status:      models.StatusDraft,
		Attachments: attachmentInfo,
		SentBy:      &createdBy,
		ScheduledAt: req.ScheduledAt,
		CreatedAt:   now,
		UpdatedAt:   &now,
	}

	if err := s.logRepo.Create(ctx, draft); err != nil {
		return nil, err
	}

	response := models.ToNotificationLogResponse(draft)
	return &response, nil
}

// UpdateDraft updates an existing draft
func (s *NotificationService) UpdateDraft(ctx context.Context, id uuid.UUID, req *models.UpdateDraftRequest) (*models.NotificationLogResponse, error) {
	draft, err := s.logRepo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if draft.Category != models.CategoryDraft {
		return nil, fmt.Errorf("can only update drafts")
	}

	// Update fields if provided
	if len(req.To) > 0 {
		var recipients models.RecipientArray
		for _, email := range req.To {
			recipients = append(recipients, models.RecipientInfo{
				Channel: email,
				Type:    "to",
				Status:  "draft",
			})
		}
		draft.Recipients = recipients
	}

	if len(req.CC) > 0 {
		draft.CC = req.CC
	}
	if len(req.BCC) > 0 {
		draft.BCC = req.BCC
	}
	if req.Subject != "" {
		draft.Subject = req.Subject
	}
	if req.Body != "" {
		draft.Body = req.Body
	}
	if req.BodyHTML != "" {
		draft.BodyHTML = req.BodyHTML
	}
	if req.ScheduledAt != nil {
		draft.ScheduledAt = req.ScheduledAt
	}

	// Update attachments if provided
	if len(req.Attachments) > 0 {
		var attachmentInfo models.AttachmentArray
		for _, att := range req.Attachments {
			attachmentInfo = append(attachmentInfo, models.AttachmentInfo{
				Filename:    att.Filename,
				ContentType: att.ContentType,
				Size:        int64(len(att.Data)),
			})
		}
		draft.Attachments = attachmentInfo
	}

	now := time.Now()
	draft.UpdatedAt = &now

	if err := s.logRepo.Update(ctx, draft); err != nil {
		return nil, err
	}

	response := models.ToNotificationLogResponse(draft)
	return &response, nil
}

// SendDraft sends a draft email
func (s *NotificationService) SendDraft(ctx context.Context, id uuid.UUID) (*models.NotificationLogResponse, error) {
	draft, err := s.logRepo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if draft.Category != models.CategoryDraft {
		return nil, fmt.Errorf("can only send drafts")
	}

	// Extract TO recipients from Recipients array
	var to []string
	for _, r := range draft.Recipients {
		if r.Type == "to" {
			to = append(to, r.Channel)
		}
	}

	// Convert AttachmentInfo to AttachmentData for sending
	var attachments []models.AttachmentData
	for _, att := range draft.Attachments {
		// Note: We don't have the actual file data stored, so we can't send attachments from drafts
		// This is a limitation - in a real system, you'd store attachment files separately
		attachments = append(attachments, models.AttachmentData{
			Filename:    att.Filename,
			ContentType: att.ContentType,
			Data:        []byte{}, // Empty data - need to store files separately
		})
	}

	// Send the email using SendNotification
	result, err := s.SendNotification(
		ctx,
		draft.Channel,
		nil,
		draft.Language,
		to,
		draft.CC,
		draft.BCC,
		draft.Subject,
		draft.Body,
		nil,
		attachments,
		draft.SentBy,
		nil,
	)
	if err != nil {
		return nil, err
	}

	// Delete the draft after successful send
	_ = s.logRepo.Delete(ctx, id)

	// Convert NotificationLog to NotificationLogResponse
	response := models.ToNotificationLogResponse(result.SentLog)
	return &response, nil
}

// MarkAsRead marks an email as read/unread
func (s *NotificationService) MarkAsRead(ctx context.Context, id uuid.UUID, isRead bool) error {
	return s.logRepo.MarkAsRead(ctx, id, isRead)
}

// ToggleStar toggles star/unstar on an email
func (s *NotificationService) ToggleStar(ctx context.Context, id uuid.UUID, isStarred bool) error {
	return s.logRepo.ToggleStar(ctx, id, isStarred)
}

// MoveToCategory moves email to a different category/folder
func (s *NotificationService) MoveToCategory(ctx context.Context, id uuid.UUID, category string) error {
	// Validate category
	validCategories := []string{
		models.CategoryInbox,
		models.CategorySent,
		models.CategoryDraft,
		models.CategoryOutbox,
		models.CategoryTrash,
		models.CategorySpam,
	}

	valid := false
	for _, c := range validCategories {
		if category == c {
			valid = true
			break
		}
	}

	if !valid {
		return fmt.Errorf("invalid category: %s", category)
	}

	return s.logRepo.MoveToCategory(ctx, id, category)
}

// BulkMoveToCategory moves multiple emails to a category
func (s *NotificationService) BulkMoveToCategory(ctx context.Context, ids []uuid.UUID, category string) error {
	return s.logRepo.BulkMoveToCategory(ctx, ids, category)
}

// BulkDelete deletes multiple emails
func (s *NotificationService) BulkDelete(ctx context.Context, ids []uuid.UUID) error {
	return s.logRepo.BulkDelete(ctx, ids)
}

// SaveInboundNotification saves an inbound notification (received email/SMS)
func (s *NotificationService) SaveInboundNotification(ctx context.Context, log *models.NotificationLog) error {
	return s.logRepo.Create(ctx, log)
}

// ReplyToNotification sends a reply to an existing email and maintains threading
func (s *NotificationService) ReplyToNotification(ctx context.Context, originalID uuid.UUID, to []string, cc []string, bcc []string, subject string, body string, bodyHTML string, sentBy *uuid.UUID) (*models.NotificationLogResponse, error) {
	// Get the original email
	original, err := s.logRepo.FindByID(ctx, originalID)
	if err != nil {
		return nil, fmt.Errorf("original email not found: %w", err)
	}

	// Determine thread ID
	threadID := original.ThreadID
	if threadID == nil {
		// If original email has no thread, use its ID as the thread ID
		threadID = &original.ID
	}

	// Auto-prefix subject with "Re:" if not already present
	if subject != "" && !strings.HasPrefix(subject, "Re:") {
		subject = "Re: " + subject
	} else if subject == "" && original.Subject != "" {
		subject = "Re: " + original.Subject
	}

	// Send the reply
	result, err := s.SendNotification(
		ctx,
		original.Channel,
		nil,
		original.Language,
		to,
		cc,
		bcc,
		subject,
		body,
		nil,
		nil,
		sentBy,
		nil,
	)
	if err != nil {
		return nil, err
	}

	// Update the sent email with threading info
	result.SentLog.ThreadID = threadID
	result.SentLog.InReplyTo = &originalID
	if err := s.logRepo.Update(ctx, result.SentLog); err != nil {
		return nil, err
	}

	// Also update original email's thread_id if it didn't have one
	if original.ThreadID == nil {
		original.ThreadID = threadID
		_ = s.logRepo.Update(ctx, original)
	}

	response := models.ToNotificationLogResponse(result.SentLog)
	return &response, nil
}

// UpdateAttachmentURLs updates the attachment URLs in an existing notification
func (s *NotificationService) UpdateAttachmentURLs(ctx context.Context, id uuid.UUID, attachments models.AttachmentArray) error {
	log, err := s.logRepo.FindByID(ctx, id)
	if err != nil {
		return err
	}

	log.Attachments = attachments
	now := time.Now()
	log.UpdatedAt = &now

	return s.logRepo.Update(ctx, log)
}

func (s *NotificationService) SetMetaOnLogs(ctx context.Context, ids []uuid.UUID, meta *models.NotificationMeta) error {
	return s.logRepo.SetMeta(ctx, ids, meta)
}

// FindLogsByMetaIDs returns outbound logs tagged with the given metadata IDs.
func (s *NotificationService) FindLogsByMetaIDs(ctx context.Context, ids []string) ([]models.NotificationLog, error) {
	return s.logRepo.FindByMetaIDs(ctx, ids)
}

func (s *NotificationService) SetArContentOnLogs(ctx context.Context, ids []uuid.UUID, subjectAr, bodyAr string) error {
	return s.logRepo.SetArContent(ctx, ids, subjectAr, bodyAr)
}

// SetIncidentIDOnLogs tags notification log rows with the incident they belong to,
// so they can be surfaced in the incident's Communication history tab.
func (s *NotificationService) SetIncidentIDOnLogs(ctx context.Context, ids []uuid.UUID, incidentID uuid.UUID) error {
	return s.logRepo.SetIncidentID(ctx, ids, incidentID)
}

// placeholderRe matches {{key}} and {{.key}} patterns (key may contain letters, digits, underscores).
var placeholderRe = regexp.MustCompile(`\{\{\.?([A-Za-z0-9_]+)\}\}`)

// RenderTemplate substitutes variables into a template string.
// SendByActionType sends all active templates matching actionType+channel to the given recipients.
// Each active template is sent as a separate notification.
// Returns an error only when NO active templates are found.
func (s *NotificationService) SendByActionType(
	ctx context.Context,
	actionType, channel, language string,
	to []string,
	variables map[string]string,
	sentBy *uuid.UUID,
) error {
	return s.sendByActionType(ctx, actionType, channel, language, to, variables, sentBy, nil)
}

// SendByActionTypeForIncident behaves like SendByActionType but additionally tags every
// resulting notification log with incidentID, so it surfaces in the incident's communication history.
func (s *NotificationService) SendByActionTypeForIncident(
	ctx context.Context,
	actionType, channel, language string,
	to []string,
	variables map[string]string,
	sentBy *uuid.UUID,
	incidentID uuid.UUID,
) error {
	return s.sendByActionType(ctx, actionType, channel, language, to, variables, sentBy, &incidentID)
}

func (s *NotificationService) sendByActionType(
	ctx context.Context,
	actionType, channel, language string,
	to []string,
	variables map[string]string,
	sentBy *uuid.UUID,
	incidentID *uuid.UUID,
) error {
	templates, err := s.templateRepo.FindActiveByActionTypeAndChannel(ctx, actionType, channel)
	if err != nil || len(templates) == 0 {
		return fmt.Errorf("no active %s templates found for channel %s", actionType, channel)
	}
	log.Printf("[SendByActionType] action=%s channel=%s lang=%s recipients=%v templates_found=%d", actionType, channel, language, to, len(templates))
	var lastErr error
	for _, tpl := range templates {
		code := tpl.Code
		log.Printf("[SendByActionType] sending template code=%s body_en_len=%d body_ar_len=%d", code, len(tpl.BodyEN), len(tpl.BodyAR))
		result, sendErr := s.SendNotification(
			ctx, channel, &code, language,
			to, nil, nil,
			"", "", variables, nil, sentBy, nil,
		)
		if incidentID != nil && result != nil && result.SentLog != nil {
			_ = s.SetIncidentIDOnLogs(ctx, []uuid.UUID{result.SentLog.ID}, *incidentID)
		}
		if sendErr != nil {
			log.Printf("[SendByActionType] template %s send failed: %v", code, sendErr)
			lastErr = sendErr
		} else {
			log.Printf("[SendByActionType] template %s sent OK", code)
		}
	}
	return lastErr
}

// Matching is case-insensitive: {{Incident_Number}} matches vars["incident_number"].
// Supports both {{variable_name}} and {{.variable_name}} syntax.
// Unknown variables are left unchanged in the output (never errors).
// Logs which variables were substituted and which placeholders remain unmapped.
func RenderTemplate(tpl string, vars map[string]string) (string, error) {
	// Build a lowercase-keyed copy for case-insensitive lookups.
	lower := make(map[string]string, len(vars))
	for k, v := range vars {
		lower[strings.ToLower(k)] = v
	}

	var substituted []string
	result := placeholderRe.ReplaceAllStringFunc(tpl, func(match string) string {
		// Extract inner key, strip optional leading dot.
		sub := placeholderRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		key := strings.ToLower(strings.TrimSpace(sub[1]))
		if v, ok := lower[key]; ok {
			substituted = append(substituted, sub[1]) // log original casing
			return v
		}
		return match // leave unrecognised placeholders as-is
	})

	// Detect any remaining unmapped placeholders.
	unmapped := placeholderRe.FindAllString(result, -1)
	if len(unmapped) > 0 {
		log.Printf("[RenderTemplate] WARNING: %d unmapped placeholder(s) remain: %v | substituted: %v",
			len(unmapped), unmapped, substituted)
	}

	return result, nil
}

// TemplateUsesReportLink reports whether the template (any language, subject or body)
// contains the citizen report variables {{report_url}} / {{report_link}}.
func (s *NotificationService) TemplateUsesReportLink(ctx context.Context, templateCode, channel string) bool {
	tpl, err := s.templateRepo.FindByCode(ctx, templateCode, channel)
	if err != nil || tpl == nil {
		return false
	}
	return containsReportVar(tpl.BodyEN, tpl.BodyAR, tpl.SubjectEN, tpl.SubjectAR)
}

func containsReportVar(texts ...string) bool {
	for _, t := range texts {
		l := strings.ToLower(t)
		if strings.Contains(l, "{{report_url}}") || strings.Contains(l, "{{report_link}}") {
			return true
		}
	}
	return false
}
