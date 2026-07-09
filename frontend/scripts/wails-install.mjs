import { spawn } from "node:child_process"
import { existsSync } from "node:fs"
import { dirname, join, resolve } from "node:path"
import { fileURLToPath } from "node:url"

const scriptDir = dirname(fileURLToPath(import.meta.url))
const frontendDir = resolve(scriptDir, "..")
const repoRoot = resolve(frontendDir, "..")
const sidecarDir = join(repoRoot, "sidecar", "llm-runtime")
const npmBin = process.platform === "win32" ? "npm.cmd" : "npm"

async function run(command, args, cwd) {
  await new Promise((resolvePromise, rejectPromise) => {
    const child = spawn(command, args, {
      cwd,
      stdio: "inherit",
      // On Windows, npm is a `.cmd` shim. Node >=18.20/20.12/22 refuses to
      // spawn .cmd/.bat without a shell (CVE-2024-27980), raising EINVAL, so
      // run through the shell there.
      shell: process.platform === "win32",
    })
    child.on("error", rejectPromise)
    child.on("exit", (code) => {
      if (code === 0) {
        resolvePromise()
        return
      }
      rejectPromise(new Error(`${command} ${args.join(" ")} failed with exit code ${code}`))
    })
  })
}

async function installWorkspace(name, dir) {
  const manifest = join(dir, "package.json")
  if (!existsSync(manifest)) {
    throw new Error(`${name} package.json not found at ${manifest}`)
  }

  console.log(`[wails-install] Installing ${name} dependencies`)
  await run(npmBin, ["install"], dir)
}

await installWorkspace("frontend", frontendDir)
await installWorkspace("LLM sidecar", sidecarDir)
