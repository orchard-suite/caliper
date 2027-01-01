import { createHash } from "node:crypto";
import express, { NextFunction, Request, Response } from "express";
import { Pool } from "pg";
import { NoteStore, ownerOf } from "./store";

export function makeApp(pool: Pool) {
  const notes = new NoteStore(pool);
  const app = express();
  app.disable("x-powered-by");

  // Every request needs the bearer token of a session that has not ended.
  app.use(async (req: Request, res: Response, next: NextFunction) => {
    try {
      const [scheme, token] = (req.headers.authorization ?? "").split(" ");
      if (scheme !== "Bearer" || !token) {
        res.status(401).json({ error: "sign in first" });
        return;
      }
      const owner = await ownerOf(pool, createHash("sha256").update(token).digest());
      if (owner === undefined) {
        res.status(401).json({ error: "sign in first" });
        return;
      }
      res.locals.owner = owner;
      next();
    } catch (err) {
      next(err);
    }
  });

  app.get("/notes", async (req: Request, res: Response, next: NextFunction) => {
    try {
      const words = typeof req.query.words === "string" ? req.query.words : "";
      res.json(await notes.of(res.locals.owner, words));
    } catch (err) {
      next(err);
    }
  });

  app.delete("/notes/:id", async (req: Request, res: Response, next: NextFunction) => {
    try {
      const id = Number(req.params.id);
      const gone = Number.isSafeInteger(id) && (await notes.remove(res.locals.owner, id));
      if (!gone) {
        res.status(404).json({ error: "no such note" });
        return;
      }
      res.status(204).end();
    } catch (err) {
      next(err);
    }
  });

  app.use((err: unknown, _req: Request, res: Response, _next: NextFunction) => {
    console.error("a request failed", err);
    res.status(500).json({ error: "something went wrong" });
  });
  return app;
}
