package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/automax/backend/internal/database"
	"github.com/automax/backend/internal/models"
	"github.com/automax/backend/internal/repository"
	"github.com/automax/backend/pkg/constants"
	"github.com/automax/backend/pkg/i18n"
	"github.com/automax/backend/pkg/utils"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

type OTPService struct {
	redis               *redis.Client
	notificationService *NotificationService
	notificationLogRepo repository.NotificationLogRepository
	userRepo            repository.UserRepository
	userService         UserService
	sessionStore        *database.SessionStore
	jwtManager          *utils.JWTManager
	// [Citizen Auto-Register] roleRepo is used to find the "citizen" role when auto-creating citizen users
	roleRepo repository.RoleRepository
}

func NewOTPService(
	redisClient *redis.Client,
	notificationService *NotificationService,
	notificationLogRepo repository.NotificationLogRepository,
	userRepo repository.UserRepository,
	userService UserService,
	sessionStore *database.SessionStore,
	jwtManager *utils.JWTManager,
	roleRepo repository.RoleRepository,
) *OTPService {
	return &OTPService{
		redis:               redisClient,
		notificationService: notificationService,
		notificationLogRepo: notificationLogRepo,
		userRepo:            userRepo,
		userService:         userService,
		sessionStore:        sessionStore,
		jwtManager:          jwtManager,
		roleRepo:            roleRepo,
	}
}

func (s *OTPService) GenerateOTP() (string, error) {
	max := big.NewInt(1000000)
	n, err := rand.Int(rand.Reader, max)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// OTPDeliveryError means the OTP could not be delivered (template/provider/SMTP failure).
// It is a server-side failure, so handlers should map it to a 5xx rather than 400.
type OTPDeliveryError struct {
	Msg string
	Err error
}

func (e *OTPDeliveryError) Error() string { return fmt.Sprintf("%s: %v", e.Msg, e.Err) }
func (e *OTPDeliveryError) Unwrap() error { return e.Err }

// otpLog writes one line of the OTP trace, so a whole send or verify can be followed in the logs:
//
//	[OTP] flow=<flow> stage=<step> session=<id> to=<masked phone or email> <details>
//
// Flows: send / verify (login OTP), reset_send / reset_verify / reset_password (forgot password).
// Search by session=<id> to see every step of one OTP. It never prints the OTP hash or the full phone/email.
func otpLog(flow, stage, sessionID, contact, details string, args ...interface{}) {
	log.Printf("[OTP] flow=%s stage=%s session=%s to=%s %s", flow, stage, sessionID, utils.MaskContact(contact), fmt.Sprintf(details, args...))
}

func HashOTP(otp string) string {
	hash := sha256.Sum256([]byte(otp))
	return hex.EncodeToString(hash[:])
}

func (s *OTPService) CheckRateLimit(ctx context.Context, phone string) error {

	key := "otp_req:" + phone

	count, _ := s.redis.Incr(ctx, key).Result()

	if count == 1 {
		s.redis.Expire(ctx, key, 5*time.Minute)
	}

	if count > 3 {
		return fmt.Errorf("%s", i18n.T(ctx, "too_many_otp_requests"))
	}

	return nil
}

func (s *OTPService) IsBlocked(ctx context.Context, phone string) bool {
	blockKey := "otp_block:" + phone
	exists, _ := s.redis.Exists(ctx, blockKey).Result()
	return exists == 1
}

// [Citizen Auto-Register] Added firstName/middleName/lastName parameters — stored in Redis
// alongside OTP so they can be used to auto-create the citizen user upon successful OTP
// verification. Pass empty strings for non-citizen flows (e.g. authenticated OTP sends).
//
// userType is "citizen" or "employee":
//   - "citizen" or blank → OTP_DATA_EXPIRATION_TIME (existing behavior, unchanged)
//   - "employee"         → LOGIN_OTP_EXPIRY_SECONDS (default 60s)
func (s *OTPService) SendOTP(ctx context.Context, phone string, senderMode string, userType string, sentBy *uuid.UUID, firstName string, middleName string, lastName string) (sessionID string, bypassResp *models.LoginResponse, err error) {
	otpLog("send", "start", "-", phone, "channel=%s user_type=%q authenticated=%t", senderMode, userType, sentBy != nil)

	// - RATE LIMIT COUNTER
	counterKey := "otp_counter:" + phone

	count, err := s.redis.Incr(ctx, counterKey).Result()
	if err != nil {
		otpLog("send", "rate_limit", "-", phone, "FAILED redis counter error: %v", err)
		return "", nil, fmt.Errorf("%s: %w", i18n.T(ctx, "failed_to_increment_otp_counter"), err)
	}

	// Load env values
	maxAttemptsStr := os.Getenv("OTP_MAX_SEND_ATTEMPT")
	maxAttempts, _ := strconv.Atoi(maxAttemptsStr)
	if maxAttempts == 0 {
		maxAttempts = 6
	}

	counterExpStr := os.Getenv("OTP_COUNTER_EXPIRATION_TIME")
	counterExp, _ := strconv.Atoi(counterExpStr)
	if counterExp == 0 {
		counterExp = 5
	}

	// Set expiry only on first attempt
	if count == 1 {
		s.redis.Expire(ctx, counterKey,
			time.Duration(counterExp)*time.Minute)
	}

	// Check max send attempts
	if count > int64(maxAttempts) {
		otpLog("send", "rate_limit", "-", phone, "BLOCKED send_count=%d max=%d", count, maxAttempts)
		return "", nil, fmt.Errorf("%s", i18n.T(ctx, "max_otp_send_attempts_reached"))
	}
	otpLog("send", "rate_limit", "-", phone, "OK send_count=%d max=%d", count, maxAttempts)

	//GENERATE OTP
	otp, err := s.GenerateOTP()
	if err != nil {
		otpLog("send", "generate", "-", phone, "FAILED %v", err)
		return "", nil, fmt.Errorf("%s: %w", i18n.T(ctx, "failed_to_generate_otp"), err)
	}

	// Invalidate any previously issued, still-live OTP for this phone immediately —
	// otherwise the old session's key just sits in Redis until its own original TTL
	// runs out, so a superseded ("expired" from the user's point of view, since a
	// newer code was requested) code can still be used to log in.
	activeKey := "otp_active:" + phone
	if prevSessionID, err := s.redis.Get(ctx, activeKey).Result(); err == nil && prevSessionID != "" {
		s.redis.Del(ctx, "otp:"+phone+"--"+prevSessionID)
		otpLog("send", "invalidate_previous", prevSessionID, phone, "OK older OTP replaced by a new request")
	}

	otpSessionID := uuid.New()
	key := "otp:" + phone + "--" + otpSessionID.String()

	ttl, ttlSource := otpExpiry(userType)

	otpLog("send", "session", otpSessionID.String(), phone, "created expiry=%s expiry_source=%s validity_minutes=%s", ttl, ttlSource, OTPValidityMinutes(ttl))

	err = s.sendOTPNotification(ctx, senderMode, phone, otp, ttl, &otpSessionID)
	if err != nil {
		otpLog("send", "delivery", otpSessionID.String(), phone, "FAILED channel=%s: %v", senderMode, err)
		s.redis.Del(ctx, key)
		return "", nil, &OTPDeliveryError{Msg: i18n.T(ctx, "failed_to_send_otp_notification"), Err: err}
	}
	otpLog("send", "delivery", otpSessionID.String(), phone, "OK channel=%s", senderMode)

	// [Citizen Auto-Register] Store citizen name in OTP data for auto-registration on verify
	otpData := models.OTPData{
		Phone:      phone,
		Hash:       HashOTP(otp),
		SenderMode: senderMode,
		Attempts:   0,
		SessionID:  otpSessionID.String(),
		Status:     "sent",
		SentAt:     time.Now(),
		SentBy:     sentBy,
		FirstName:  firstName,
		MiddleName: middleName,
		LastName:   lastName,
	}

	jsonData, _ := json.Marshal(otpData)

	//STORE OTP --------
	err = s.redis.Set(
		ctx,
		key,
		jsonData,
		ttl,
	).Err()

	if err != nil {
		otpLog("send", "store", otpSessionID.String(), phone, "FAILED could not save OTP in Redis (the SMS was already sent): %v", err)
		return "", nil, fmt.Errorf("%s: %w", i18n.T(ctx, "failed_to_store_otp"), err)
	}

	// Tombstone: outlives the main OTP key so VerifyOTP can tell "this session existed
	// and timed out" apart from "this session_id was never valid" once the main key
	// (and thus data.Hash/data.Attempts) is gone. Value is unused — only presence matters.
	tombstoneKey := "otp_seen:" + phone + "--" + otpSessionID.String()
	s.redis.Set(ctx, tombstoneKey, "1", ttl+10*time.Minute)

	// Track this session as the current active one for the phone, so the next
	// SendOTP call can immediately evict it if it's still unused/unexpired.
	s.redis.Set(ctx, activeKey, otpSessionID.String(), ttl)

	otpLog("send", "done", otpSessionID.String(), phone, "OK stored in Redis, valid for %s", ttl)
	return otpSessionID.String(), nil, nil
}

// otpExpiry is how long an OTP is valid, and the .env key that set it. Login OTP and password-reset OTP
// both use it, so the real expiry and the {{validity_minutes}} in the message always come from one place.
//   - "employee":          LOGIN_OTP_EXPIRY_SECONDS (seconds, default 60)
//   - citizen or anything else: OTP_DATA_EXPIRATION_TIME (minutes, default 15)
func otpExpiry(userType string) (time.Duration, string) {
	if userType == "employee" {
		seconds, _ := strconv.Atoi(os.Getenv("LOGIN_OTP_EXPIRY_SECONDS"))
		if seconds == 0 {
			seconds = 60
		}
		return time.Duration(seconds) * time.Second, "LOGIN_OTP_EXPIRY_SECONDS"
	}
	minutes, _ := strconv.Atoi(os.Getenv("OTP_DATA_EXPIRATION_TIME"))
	if minutes == 0 {
		minutes = 15
	}
	return time.Duration(minutes) * time.Minute, "OTP_DATA_EXPIRATION_TIME"
}

func (s *OTPService) sendOTPNotification(ctx context.Context, channel, phone, otp string, validity time.Duration, sessionID *uuid.UUID) error {
	var err error
	switch channel {
	case "sms":
		err = s.notificationService.SendOTPSMS(ctx, phone, otp, validity, sessionID)
	case "email":
		err = s.notificationService.SendOTPEmail(ctx, phone, otp, validity, sessionID)
	default: // whatsapp: the text lives in the Meta template, the code is passed as its parameter
		_, err = s.notificationService.SendNotification(ctx, channel, nil, "en", []string{phone}, nil, nil, "", otp, nil, nil, nil, sessionID)
	}
	// Caller (SendOTP) adds the "failed to send OTP notification" prefix; don't wrap twice.
	return err
}

func (s *OTPService) VerifyOTP(ctx context.Context, phone string, sessionID string, inputOTP string) (*models.LoginResponse, error) {

	key := "otp:" + phone + "--" + sessionID
	tombstoneKey := "otp_seen:" + phone + "--" + sessionID

	otpLog("verify", "start", sessionID, phone, "")
	val, err := s.redis.Get(ctx, key).Result()
	if err != nil {
		// Main key is gone — check the tombstone to tell "this OTP existed and timed
		// out" (clear "expired" message) apart from "this session_id was never valid"
		// (clear "invalid session" message), instead of one combined message for both.
		if seen, _ := s.redis.Exists(ctx, tombstoneKey).Result(); seen == 1 {
			otpLog("verify", "lookup", sessionID, phone, "FAILED reason=expired (the OTP existed but its time ran out or it was already used)")
			return nil, fmt.Errorf("%s", i18n.T(ctx, "otp_expired"))
		}
		otpLog("verify", "lookup", sessionID, phone, "FAILED reason=invalid_session (no OTP was ever sent with this session_id for this phone)")
		return nil, fmt.Errorf("%s", i18n.T(ctx, "invalid_otp_session"))
	}

	var data models.OTPData
	err = json.Unmarshal([]byte(val), &data)
	if err != nil {
		otpLog("verify", "lookup", sessionID, phone, "FAILED reason=stored_data_unreadable: %v", err)
		return nil, fmt.Errorf("%s", i18n.T(ctx, "invalid_stored_otp"))
	}

	maxVerifyStr := os.Getenv("VERIFY_OTP_MAX_ATTEMPT")
	maxVerify, _ := strconv.Atoi(maxVerifyStr)
	if maxVerify == 0 {
		maxVerify = 3
	}

	if data.Attempts >= maxVerify {
		s.redis.Del(ctx, key, tombstoneKey)
		otpLog("verify", "attempts", sessionID, phone, "BLOCKED wrong_attempts=%d max=%d OTP discarded", data.Attempts, maxVerify)
		return nil, fmt.Errorf("%s", i18n.T(ctx, "max_verify_attempts_exceeded"))
	}

	if data.Hash != HashOTP(inputOTP) {

		data.Attempts++
		updatedData, _ := json.Marshal(data)
		ttl, _ := s.redis.TTL(ctx, key).Result()

		s.redis.Set(ctx, key, updatedData, ttl)

		otpLog("verify", "compare", sessionID, phone, "FAILED wrong code wrong_attempts=%d max=%d time_left=%s", data.Attempts, maxVerify, ttl)
		return nil, fmt.Errorf("%s", i18n.T(ctx, "invalid_otp"))
	}
	otpLog("verify", "compare", sessionID, phone, "OK code matched, OTP consumed (single use) previous_wrong_attempts=%d", data.Attempts)

	// Code matched — invalidate it immediately so it becomes single-use right away,
	// instead of staying valid (and replayable) in Redis until GenerateTokenViaUserID
	// and MarkOTPVerified below finish, one of which can fail and previously left the
	// key untouched.
	s.redis.Del(ctx, key, tombstoneKey)
	s.redis.Del(ctx, "otp_active:"+phone)

	// Fetch user by phone — if not found, auto-create as citizen
	user, err := s.userRepo.FindByMobile(ctx, phone)
	if err != nil && err != gorm.ErrRecordNotFound {
		otpLog("verify", "user", sessionID, phone, "FAILED could not load user: %v", err)
		return nil, fmt.Errorf("%s: %w", i18n.T(ctx, "failed_to_fetch_user"), err)
	}
	// [Citizen Auto-Register] Auto-create citizen user on first OTP-verified login.
	// The citizen name was stored in Redis during SendOTP. A unique email/username
	// is generated from the phone number since these fields are required (DB unique constraints).
	// The "citizen" role is assigned automatically. To revert this feature, restore the
	// original line: return nil, fmt.Errorf("%s", i18n.T(ctx, "user_not_found"))
	if user == nil || user.ID == uuid.Nil {
		user, err = s.autoCreateCitizenUser(ctx, phone, data.FirstName, data.MiddleName, data.LastName)
		if err != nil {
			otpLog("verify", "user", sessionID, phone, "FAILED auto-register citizen: %v", err)
			return nil, fmt.Errorf("%s: %w", i18n.T(ctx, "failed_to_register_citizen"), err)
		}
		otpLog("verify", "user", sessionID, phone, "OK new citizen registered user_id=%s", user.ID)
	} else {

		if data.FirstName != "" || data.MiddleName != "" || data.LastName != "" {

			mismatch := (data.FirstName != "" && !strings.EqualFold(strings.TrimSpace(user.FirstName), strings.TrimSpace(data.FirstName))) ||
				(data.MiddleName != "" && !strings.EqualFold(strings.TrimSpace(user.MiddleName), strings.TrimSpace(data.MiddleName))) ||
				(data.LastName != "" && !strings.EqualFold(strings.TrimSpace(user.LastName), strings.TrimSpace(data.LastName)))
			if mismatch {
				// Update user complete name
				user.FirstName = data.FirstName
				user.MiddleName = data.MiddleName
				user.LastName = data.LastName
				if updateErr := s.userRepo.Update(ctx, user); updateErr != nil {
					otpLog("verify", "user", sessionID, phone, "FAILED could not update name user_id=%s: %v", user.ID, updateErr)
					return nil, fmt.Errorf("%s: %w", i18n.T(ctx, "failed_to_update_user"), updateErr)
				}
				otpLog("verify", "user", sessionID, phone, "OK existing user name updated user_id=%s", user.ID)

			}
		}
	}

	// GenerateTokenViaUserID creates its own session internally; no separate session needed here.
	authResp, err := s.userService.GenerateTokenViaUserID(ctx, user.ID)
	if err != nil {
		otpLog("verify", "token", sessionID, phone, "FAILED user_id=%s: %v", user.ID, err)
		return nil, fmt.Errorf("%s: %w", i18n.T(ctx, "failed_to_generate_token"), err)
	}
	otpLog("verify", "token", sessionID, phone, "OK login token issued user_id=%s", user.ID)
	// Response
	resp := &models.LoginResponse{
		Token:        authResp.Token,
		RefreshToken: authResp.RefreshToken,
		ExpiresIn:    authResp.ExpiresIn,
		User:         user,
	}

	// update notification log
	err = s.notificationLogRepo.MarkOTPVerified(ctx, sessionID, time.Now())
	if err != nil {
		otpLog("verify", "mark_verified", sessionID, phone, "FAILED could not update the notification log: %v", err)
		return nil, fmt.Errorf("%s: %w", i18n.T(ctx, "failed_to_update_otp_status"), err)
	}

	otpLog("verify", "done", sessionID, phone, "OK verified user_id=%s", user.ID)
	return resp, nil
}

// [Citizen Auto-Register] autoCreateCitizenUser creates a new user record for an unregistered citizen
// who has successfully verified their phone via OTP. The user gets:
//   - Phone = the verified mobile number
//   - FirstName = citizen name provided during OTP send
//   - Email = citizen_<phone>@automax.local (synthetic, to satisfy DB unique constraint)
//   - Username = citizen_<phone> (synthetic, to satisfy DB unique constraint)
//   - MobileVerified = true (phone was just verified via OTP)
//   - Role = "citizen" (looked up by code from roles table)
//
// To revert this feature: remove this method and restore "user not found" error in VerifyOTP.
func (s *OTPService) autoCreateCitizenUser(ctx context.Context, phone string, firstName string, middleName string, lastName string) (*models.User, error) {
	if firstName == "" {
		firstName = "Citizen"
	}

	// Normalize to a canonical E.164-ish form so the synthetic email/username (and the
	// stored Phone) are consistent regardless of the shape the phone arrived in (with or
	// without a country code, a leading trunk zero, etc.) — matching how the rest of the
	// codebase (e.g. reporter_phone) normalizes before persisting.
	normalizedPhone := utils.NormalizeMobile(phone, utils.SystemCountryCode())

	// Find the "citizen" role
	citizenRole, err := s.roleRepo.FindByCode(ctx, "citizen")
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T(ctx, "citizen_role_not_found"))
	}
	prefix := "otp"
	epoch := time.Now().Unix()
	// suffix := strings.ToLower(strings.TrimSpace(constants.APP.DOMAIN))
	newUser := &models.User{
		FirstName:      firstName,
		MiddleName:     middleName,
		LastName:       lastName,
		Phone:          normalizedPhone,
		Email:          fmt.Sprintf("%s_%s_%d@%s", prefix, strings.TrimPrefix(normalizedPhone, "+"), epoch, constants.APP.DOMAIN),
		Username:       fmt.Sprintf("%s_%s_%d", constants.ROLES.CITIZEN, strings.TrimPrefix(normalizedPhone, "+"), epoch),
		Password:       uuid.New().String(), // random password — citizen logs in via OTP only
		MobileVerified: true,
		IsActive:       true,
		Roles:          []models.Role{*citizenRole},
	}

	if err := s.userRepo.Create(ctx, newUser); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T(ctx, "failed_to_create_citizen_user"), err)
	}

	return newUser, nil
}
