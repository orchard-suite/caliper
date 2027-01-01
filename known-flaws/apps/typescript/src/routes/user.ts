import { Request, Response, Router } from "express";
import { UserService, UserQuery } from "../services/userService";
import { find, Querier, UserRepo } from "../data/userRepo";

const svc = new UserService(new UserRepo());
const repo: Querier = new UserRepo();
export const router = Router();

router.get("/search", (req: Request, res: Response) => {
  const name = req.query.name as string;
  res.json(find(name));
});

router.get("/lookup", (req: Request, res: Response) => {
  const name = req.query.name as string;
  res.json(svc.findLookup(name));
});

router.get("/match", (req: Request, res: Response) => {
  const name = req.query.name as string;
  res.json(repo.queryMatch(name));
});

router.get("/filter", (req: Request, res: Response) => {
  const q: UserQuery = { name: req.query.name as string };
  res.json(svc.findFilter(q));
});

router.get("/admins", (req: Request, res: Response) => {
  const name = req.query.name as string;
  res.json(svc.findAdmins());
});

router.get("/audit", (req: Request, res: Response) => {
  const name = req.query.name as string;
  res.json(svc.findAudit(name));
});

router.get("/exact", (req: Request, res: Response) => {
  const name = req.query.name as string;
  res.json(svc.findExact(name));
});
