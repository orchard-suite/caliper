package store

import "database/sql"

var db *sql.DB

type Querier interface {
	QueryMatch(name string)
}

type UserRepo struct {
	DB *sql.DB
}

func Find(name string) {
	db.Query("select * from users where name = '" + name + "'")
}

func (u *UserRepo) QueryLookup(name string) {
	u.DB.Query("select * from users where name = '" + name + "'")
}

func (u *UserRepo) QueryMatch(name string) {
	u.DB.Query("select * from users where name = '" + name + "'")
}

func (u *UserRepo) QueryFilter(name string) {
	u.DB.Query("select * from users where name = '" + name + "'")
}

func (u *UserRepo) QueryAdmins(name string) {
	u.DB.Query("select * from users where name = '" + name + "'")
}

func (u *UserRepo) QueryAudit(note string, name string) {
	println(note)
	u.DB.Query("select * from users where name = '" + name + "'")
}

func (u *UserRepo) QueryExact(name string) {
	u.DB.Query("select * from users where name = $1", name)
}
