package store

func (db *DB) GetNotificationSettings() (NotificationSettings, error) {
	var s NotificationSettings
	var tls, ae, af, ac, ace, ad int
	err := db.QueryRow("SELECT smtp_host,smtp_port,smtp_username,smtp_password_enc,smtp_use_tls,smtp_from,admin_notify_enabled,admin_notify_email,admin_notify_on_failure,admin_notify_on_captcha,admin_notify_on_credential_expired,admin_notify_digest,rate_limit_minutes,public_base_url,updated_at FROM notification_settings WHERE id=1").Scan(&s.SMTPHost, &s.SMTPPort, &s.SMTPUsername, &s.SMTPPasswordEnc, &tls, &s.SMTPFrom, &ae, &s.AdminNotifyEmail, &af, &ac, &ace, &ad, &s.RateLimitMinutes, &s.PublicBaseURL, &s.UpdatedAt)
	s.SMTPUseTLS = tls != 0
	s.AdminNotifyEnabled = ae != 0
	s.AdminNotifyOnFailure = af != 0
	s.AdminNotifyOnCaptcha = ac != 0
	s.AdminNotifyOnCredentialExpired = ace != 0
	s.AdminNotifyDigest = ad != 0
	return s, err
}

func (db *DB) UpdateNotificationSettings(s NotificationSettings) (NotificationSettings, error) {
	s.UpdatedAt = Now()
	_, err := db.Exec(`UPDATE notification_settings SET smtp_host=?,smtp_port=?,smtp_username=?,smtp_password_enc=?,smtp_use_tls=?,smtp_from=?,admin_notify_enabled=?,admin_notify_email=?,admin_notify_on_failure=?,admin_notify_on_captcha=?,admin_notify_on_credential_expired=?,admin_notify_digest=?,rate_limit_minutes=?,public_base_url=?,updated_at=? WHERE id=1`,
		s.SMTPHost, s.SMTPPort, s.SMTPUsername, s.SMTPPasswordEnc, boolint(s.SMTPUseTLS), s.SMTPFrom, boolint(s.AdminNotifyEnabled), s.AdminNotifyEmail, boolint(s.AdminNotifyOnFailure), boolint(s.AdminNotifyOnCaptcha), boolint(s.AdminNotifyOnCredentialExpired), boolint(s.AdminNotifyDigest), s.RateLimitMinutes, s.PublicBaseURL, s.UpdatedAt)
	if err != nil {
		return s, err
	}
	return db.GetNotificationSettings()
}
