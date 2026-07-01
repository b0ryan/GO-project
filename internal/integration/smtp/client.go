package smtp

import (
	"crypto/tls"
	"fmt"

	mail "github.com/go-mail/mail/v2"
	"github.com/sirupsen/logrus"
)

type Client struct {
	host string
	port int
	user string
	pass string
	log  *logrus.Logger
}

func NewClient(host string, port int, user, pass string, log *logrus.Logger) *Client {
	return &Client{host: host, port: port, user: user, pass: pass, log: log}
}

func (c *Client) SendPaymentNotification(to string, amount float64) error {
	if c.pass == "" {
		c.log.Warn("SMTP password not configured, skipping email")
		return nil
	}

	content := fmt.Sprintf(`
		<h1>Спасибо за оплату!</h1>
		<p>Сумма: <strong>%.2f RUB</strong></p>
		<small>Это автоматическое уведомление</small>
	`, amount)

	m := mail.NewMessage()
	m.SetHeader("From", c.user)
	m.SetHeader("To", to)
	m.SetHeader("Subject", "Платеж успешно проведен")
	m.SetBody("text/html", content)

	d := mail.NewDialer(c.host, c.port, c.user, c.pass)
	d.TLSConfig = &tls.Config{
		ServerName:         c.host,
		InsecureSkipVerify: false,
	}

	if err := d.DialAndSend(m); err != nil {
		c.log.WithError(err).Error("SMTP error")
		return fmt.Errorf("email sending failed")
	}

	c.log.Infof("Email sent to %s", to)
	return nil
}

func (c *Client) SendOverdueNotification(to string, amount float64, penalty float64) error {
	if c.pass == "" {
		c.log.Warn("SMTP password not configured, skipping email")
		return nil
	}

	content := fmt.Sprintf(`
		<h1>Просроченный платеж</h1>
		<p>Сумма платежа: <strong>%.2f RUB</strong></p>
		<p>Начислен штраф: <strong>%.2f RUB</strong></p>
		<small>Это автоматическое уведомление</small>
	`, amount, penalty)

	m := mail.NewMessage()
	m.SetHeader("From", c.user)
	m.SetHeader("To", to)
	m.SetHeader("Subject", "Просроченный кредитный платеж")
	m.SetBody("text/html", content)

	d := mail.NewDialer(c.host, c.port, c.user, c.pass)
	d.TLSConfig = &tls.Config{
		ServerName:         c.host,
		InsecureSkipVerify: false,
	}

	if err := d.DialAndSend(m); err != nil {
		c.log.WithError(err).Error("SMTP error")
		return fmt.Errorf("email sending failed")
	}
	return nil
}
