package main

// Reading the URL of a Kea control socket: the URL, the credentials it may
// carry kept apart from the moment the value is read, and why a value cannot
// be used.
//
// One reason to change: what makes a control socket's URL usable.

import (
	"errors"
	"net/url"

	"github.com/dimidur/kea-prom-exporter/internal/kea"
)

// Why a control socket's URL cannot be used, each worded to follow the name of
// the setting that gave it. None quotes the value, which may hold a password,
// and url.Parse's error quotes fragments of what it could not read.
var (
	errURLUnparsable          = errors.New("does not parse as a URL")
	errURLNotHTTP             = errors.New("is not an absolute http or https URL with a host")
	errURLPasswordWithoutUser = errors.New("holds a password but no user")
)

// controlURL is the URL of a control socket as read: the URL without its
// userinfo, the user and password the userinfo held, the password held as a
// kea.Password so it is never held or printed as plain text, and the problem
// that makes the value unusable, if one does.
type controlURL struct {
	target   url.URL
	user     string
	password kea.Password
	// problem is why the value cannot be used, or nil when it can. The
	// target of an unusable value is the zero URL.
	problem error
}

// Set reads value. It never fails, since the flag package or applyEnv would
// report a failure as a bad argument or keep the default, where an unusable
// URL must stop the exporter; the reason is kept in problem instead. A
// value is unusable when it does not parse, is not an absolute http or https
// URL with a host, which an opaque URL such as http:user:password@kea is
// not, or holds a password but no user, which no request could send.
func (c *controlURL) Set(value string) error {
	*c = controlURL{}
	target, err := url.Parse(value)
	if err != nil {
		c.problem = errURLUnparsable
		return nil
	}
	if (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		c.problem = errURLNotHTTP
		return nil
	}
	if target.User != nil {
		user := target.User.Username()
		password, _ := target.User.Password()
		if user == "" && password != "" {
			c.problem = errURLPasswordWithoutUser
			return nil
		}
		c.user, c.password = user, kea.NewPassword(password)
		target.User = nil
	}
	c.target = *target
	return nil
}

// UnmarshalText reads text as Set does, so it never fails either.
func (c *controlURL) UnmarshalText(text []byte) error { return c.Set(string(text)) }

// String is the URL without its userinfo, or "" when it cannot be used.
func (c *controlURL) String() string {
	return c.target.String()
}
