// Package smtptest accepts mail only on loopback. No external mailbox is contacted.
package smtptest

import (
	"bytes"
	"io"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/textproto"
	"testing"
	"time"
)

type Server struct {
	Port     int
	messages chan []byte
}

func Capture(t *testing.T) *Server {
	t.Helper()
	return listen(t, false)
}

// Reject returns the port of a server that refuses DATA with a private reply.
func Reject(t *testing.T) int {
	t.Helper()
	return listen(t, true).Port
}

func listen(t *testing.T, reject bool) *Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Port: ln.Addr().(*net.TCPAddr).Port, messages: make(chan []byte, 1)}
	done := make(chan struct{})
	t.Cleanup(func() {
		ln.Close()
		<-done
	})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			server := textproto.NewConn(conn)
			_ = server.PrintfLine("220 test")
			for {
				line, err := server.ReadLine()
				if err != nil {
					break
				}
				if line == "QUIT" {
					_ = server.PrintfLine("221 bye")
					break
				}
				if line == "DATA" {
					if reject {
						_ = server.PrintfLine("550 sensitive SMTP reply")
						break
					}
					_ = server.PrintfLine("354 continue")
					msg, err := server.ReadDotBytes()
					if err != nil {
						break
					}
					select {
					case s.messages <- msg:
					default:
						t.Error("unexpected extra SMTP message")
					}
				}
				_ = server.PrintfLine("250 ok")
			}
			server.Close()
		}
	}()
	return s
}

func (s *Server) Receive(t *testing.T) (*mail.Message, []byte) {
	t.Helper()
	var raw []byte
	select {
	case raw = <-s.messages:
	case <-time.After(time.Second):
		t.Fatal("no mail at the selected SMTP endpoint")
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if err != nil {
		t.Fatal(err)
	}
	return msg, body
}
