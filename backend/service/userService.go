package service

import "mini-coder/app/errno"

var UserSvr = UserService{}

type UserService struct{}

func (s *UserService) TestAbortError() error {
	// return nil
	return errno.ServerError
}
