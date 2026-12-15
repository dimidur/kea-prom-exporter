package main

// Reading --kea-url: the URL, the credentials it may carry kept apart from
// the moment the value is read, and why a value cannot be used.
//
// One reason to change: what makes a --kea-url value usable.

import (
	"errors"
	"net/url"

	"github.com/dimidur/kea-prom-exporter/internal/kea"
)

// Why a --kea-url value cannot be used. None quotes the value, which may
// hold a password, and url.Parse's error quotes fragments of what it could
// not read.
var (
	errKeaURLUnparsable          = errors.New("--kea-url does not parse as a URL")
	errKeaURLNotHTTP             = errors.New("--kea-url is not an absolute http or https URL with a host")
	errKeaURLPasswordWithoutUser = errors.New("--kea-url holds a password but no user")
)

// controlURL is a --kea-url value as read: the URL without its userinfo, the
// user and password the userinfo held, the password held as a kea.Password
// so it is never held or printed as plain text, and the problem that makes
// the value unusable, if one does.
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
		c.problem = errKeaURLUnparsable
		return nil
	}
	if (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		c.problem = errKeaURLNotHTTP
		return nil
	}
	if target.User != nil {
		user := target.User.Username()
		password, _ := target.User.Password()
		if user == "" && password != "" {
			c.problem = errKeaURLPasswordWithoutUser
			return nil
		}
		c.user, c.password = user, kea.NewPassword(password)
		target.User = nil
	}
	c.target = *target
	return nil
}

// String is the URL without its userinfo, or "" when it cannot be used.
func (c *controlURL) String() string {
	return c.target.String()
}
