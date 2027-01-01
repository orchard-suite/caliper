package service

import "example.com/app/store"

type UserQuery struct {
	Name string
}

type UserService struct {
	Repo *store.UserRepo
}

func (s *UserService) FindLookup(name string) {
	s.Repo.QueryLookup(name)
}

func (s *UserService) FindFilter(q UserQuery) {
	s.Repo.QueryFilter(q.Name)
}

func (s *UserService) FindAdmins() {
	s.Repo.QueryAdmins("admin")
}

func (s *UserService) FindAudit(note string) {
	s.Repo.QueryAudit(note, "admin")
}

func (s *UserService) FindExact(name string) {
	s.Repo.QueryExact(name)
}
