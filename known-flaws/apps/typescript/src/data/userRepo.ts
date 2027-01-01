import { Pool } from "pg";

const pool = new Pool();

export interface Querier {
  queryMatch(name: string): unknown;
}

export function find(name: string) {
  return pool.query("select * from users where name = '" + name + "'");
}

export class UserRepo implements Querier {
  queryLookup(name: string) {
    return pool.query("select * from users where name = '" + name + "'");
  }

  queryMatch(name: string) {
    return pool.query("select * from users where name = '" + name + "'");
  }

  queryFilter(name: string) {
    return pool.query("select * from users where name = '" + name + "'");
  }

  queryAdmins(name: string) {
    return pool.query("select * from users where name = '" + name + "'");
  }

  queryAudit(note: string, name: string) {
    console.log(note);
    return pool.query("select * from users where name = '" + name + "'");
  }

  queryExact(name: string) {
    return pool.query("select * from users where name = $1", [name]);
  }
}
