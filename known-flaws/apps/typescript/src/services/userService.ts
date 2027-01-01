import { UserRepo } from "../data/userRepo";

export interface UserQuery {
  name: string;
}

export class UserService {
  constructor(private readonly repo: UserRepo) {}

  findLookup(name: string) {
    return this.repo.queryLookup(name);
  }

  findFilter(q: UserQuery) {
    return this.repo.queryFilter(q.name);
  }

  findAdmins() {
    return this.repo.queryAdmins("admin");
  }

  findAudit(note: string) {
    return this.repo.queryAudit(note, "admin");
  }

  findExact(name: string) {
    return this.repo.queryExact(name);
  }
}
