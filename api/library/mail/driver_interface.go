package mail

type Driver interface {
	Send(email Email) error
}
