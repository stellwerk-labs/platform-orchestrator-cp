#!/usr/bin/env python3
"""Fail-closed publication wiring contracts, without invoking a publisher."""
from pathlib import Path
import re
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]


def component(directory):
    module = (directory / "go.mod").read_text().splitlines()[0]
    known = {"module github.com/stellwerk-labs/platform-orchestrator-" + name: name
             for name in ("cp", "dp", "iam")}
    if module not in known:
        raise ValueError("unknown server module identity")
    return known[module]


class WorkflowTests(unittest.TestCase):
    def assert_publisher_buildx_policy(self, workflow):
        publishers = [job for job in re.split(r"(?m)^  [a-z][a-z0-9-]*:\n", workflow)[1:]
                      if "uses: docker/build-push-action@" in job]
        self.assertEqual(len(publishers), 1)
        for job in publishers:
            steps = re.split(r"(?m)^      - name: ", job)[1:]
            setup = [step for step in steps if "uses: docker/setup-buildx-action@" in step]
            builds = [step for step in steps if "uses: docker/build-push-action@" in step]
            self.assertEqual(len(setup), 1)
            self.assertIn("uses: docker/setup-buildx-action@37fe631027851001ddb9b187196cc803df7f5f0e", setup[0])
            self.assertIn("          version: v0.38.0\n", setup[0])
            self.assertRegex(setup[0], re.compile(
                r"(?m)^          driver-opts: \|\n"
                r"            image=moby/buildkit@sha256:cec9f139f45e93c5c69c60f8b07cfad9f43f4ef6b6a6cd917527fea5ff2e3dea\n"
                r"            provenance-add-gha=false$"))
            self.assertEqual(len(builds), 2)
            for build in builds:
                self.assertIn("sbom: generator=docker/buildkit-syft-scanner@sha256:ae4f3b554449e7e25548e7d8ccc029d17357348e30c6e3df01b92bc93654d6a9", build)
                self.assertIn("provenance: mode=max", build)

    def test_every_publisher_uses_pinned_buildx_and_creation_context_opt_out(self):
        workflow = (ROOT / ".github/workflows/ci.yaml").read_text()
        self.assert_publisher_buildx_policy(workflow)

    def test_publisher_builder_policy_rejects_tool_context_and_attestation_drift(self):
        workflow = (ROOT / ".github/workflows/ci.yaml").read_text()
        changes = (
            ("version: v0.38.0", "version: v0.37.2"),
            ("provenance-add-gha=false", "provenance-add-gha=true"),
            ("image=moby/buildkit@sha256:cec9f139f45e93c5c69c60f8b07cfad9f43f4ef6b6a6cd917527fea5ff2e3dea",
             "image=moby/buildkit@sha256:" + "0" * 64),
            ("sbom: generator=docker/buildkit-syft-scanner@sha256:ae4f3b554449e7e25548e7d8ccc029d17357348e30c6e3df01b92bc93654d6a9",
             "sbom: true"),
            ("provenance: mode=max", "provenance: mode=min"),
        )
        for old, new in changes:
            with self.subTest(change=old), self.assertRaises(AssertionError):
                self.assert_publisher_buildx_policy(workflow.replace(old, new, 1))

    def assert_host_test_codegen(self, workflow):
        jobs = dict(re.findall(r"^  ([a-z][a-z0-9-]*):\n(.*?)(?=^  [a-z][a-z0-9-]*:\n|\Z)",
                               workflow, re.M | re.S))
        for job_name, target in (("unit", "test-unit"),
                                 ("integration-postgres", "test-integration-postgres")):
            job = jobs[job_name]
            self.assertIn("run: make generate", job, job_name)
            self.assertLess(job.index("run: make generate"),
                            job.index("run: make " + target), job_name)

    def test_host_package_jobs_generate_in_their_own_checkout(self):
        self.assert_host_test_codegen((ROOT / ".github/workflows/ci.yaml").read_text())

    def test_postgres_codegen_guard_rejects_missing_or_late_generation(self):
        workflow = (ROOT / ".github/workflows/ci.yaml").read_text()
        before, postgres = workflow.split("  integration-postgres:\n", 1)
        generation = "      - name: Generate\n        run: make generate\n\n"
        self.assertIn(generation, postgres)
        without_generation = postgres.replace(generation, "", 1)
        test_run = "        run: make test-integration-postgres\n"
        self.assertIn(test_run, without_generation)
        late_generation = without_generation.replace(test_run, test_run + "\n" + generation, 1)
        for case, changed in (("missing", without_generation), ("after-tests", late_generation)):
            with self.subTest(case=case), self.assertRaises(AssertionError):
                self.assert_host_test_codegen(before + "  integration-postgres:\n" + changed)

    def test_every_image_publisher_validates_complete_local_layout_first(self):
        workflow = (ROOT / ".github/workflows/ci.yaml").read_text()
        jobs = dict(re.findall(r"^  ([a-z-]+):\n(.*?)(?=^  [a-z-]+:\n|\Z)", workflow, re.M | re.S))
        producer = jobs["qualified-artifact"]
        self.assertNotIn(": write", producer)
        self.assertNotIn("environment:", producer)
        self.assertNotIn("continue-on-error:", producer)
        self.assertIn("artifact_id: ${{ steps.upload.outputs.artifact-id }}", producer)
        self.assertIn("artifact_digest: ${{ steps.upload.outputs.artifact-digest }}", producer)
        self.assertEqual(producer.count("          push: false"), 2)
        self.assertEqual(producer.count("rewrite-timestamp=true"), 2)
        self.assertEqual(producer.count("SOURCE_DATE_EPOCH=${{ env.SOURCE_DATE_EPOCH }}"), 2)
        self.assertIn("no-cache: true", producer)
        gates = ("check-server-artifact.sh", "release_content.py compare", "generate-server-sbom.sh",
                 "server-publication.py stage", 'scan-release-content.sh "$RUNNER_TEMP/server-evidence"',
                 "server-publication.py seal", "uses: actions/upload-artifact@")
        for earlier, later in zip(gates, gates[1:]):
            self.assertLess(producer.index(earlier), producer.index(later))
        self.assertIn('mv "$RUNNER_TEMP/server-image.tar" "$RUNNER_TEMP/server-evidence"', producer)
        self.assertNotIn("path: ${{ runner.temp }}/server-image-repro.tar", producer)
        self.assertIn("cosign_artifact_id: ${{ steps.upload-cosign.outputs.artifact-id }}", producer)
        self.assertIn("name: qualified-cosign-${{ github.run_id }}-${{ github.run_attempt }}", producer)
        self.assertIn("path: ${{ runner.temp }}/server-cosign/cosign", producer)
        self.assertNotIn("id-token: write", producer)
        signer_preparation = ("Retain original qualified artifact", "Setup pinned compiler for Cosign",
                              "scripts/install-release-cosign.sh", "Retain the qualified Cosign executable")
        for earlier, later in zip(signer_preparation, signer_preparation[1:]):
            self.assertLess(producer.index(earlier), producer.index(later))
        for name in ("candidate-release", "release"):
            job = jobs[name]
            self.assertIn("github.repository == 'stellwerk-labs/", job)
            self.assertIn("persist-credentials: false", job)
            self.assertIn("needs.qualified-artifact.result == 'success'", job)
            self.assertNotIn("uses: docker/build-push-action@", job)
            self.assertNotIn("uses: actions/setup-go@", job)
            self.assertNotIn("go install", job)
            self.assertNotIn("go build", job)
            self.assertIn("GOTOOLCHAIN: local", job)
            self.assertIn('--scan-only', job)
            self.assertIn("PRODUCER_RUN_ATTEMPT: ${{ needs.qualified-artifact.outputs.producer_attempt }}", job)
            self.assertIn("artifact-ids: ${{ needs.qualified-artifact.outputs.artifact_id }}", job)
            self.assertIn("if: needs.qualified-artifact.outputs.cosign_artifact_id != ''", job)
            self.assertIn("artifact-ids: ${{ needs.qualified-artifact.outputs.cosign_artifact_id }}", job)
            self.assertIn("path: ${{ runner.temp }}/server-cosign", job)
            self.assertIn('cosign="$RUNNER_TEMP/server-cosign/cosign"', job)
            self.assertIn("ARTIFACT_DIGEST: ${{ needs.qualified-artifact.outputs.artifact_digest }}", job)
            self.assertIn("INVENTORY_SHA: ${{ needs.qualified-artifact.outputs.inventory_sha }}", job)
            gates = ("server-publication.py artifact", "uses: actions/download-artifact@",
                     "server-publication.py check", "server-publication.py verify",
                     'mkdir -m 0700 -- "$RUNNER_TEMP/server-cosign"',
                     "Download the qualified Cosign executable", 'verify_release_cosign "$cosign"',
                     'chmod 0555 "$cosign"', "gh release create",
                     "check-server-artifact.sh", 'cmp "$RUNNER_TEMP/server-handoff/server-evidence/platforms.json"',
                     "server-publication.py publish", "authenticate-server-artifact.sh", "gh release edit")
            for earlier, later in zip(gates, gates[1:]):
                self.assertLess(job.index(earlier), job.index(later), name)
            self.assertNotIn("oras cp --no-tty --from-oci-layout", job)
            self.assertNotIn('mv "$RUNNER_TEMP/server-handoff/server-evidence"', job)
            self.assertIn('"$RUNNER_TEMP/server-handoff" "$INVENTORY_SHA"', job)
            self.assertEqual(job.count("INVENTORY_SHA: ${{ needs.qualified-artifact.outputs.inventory_sha }}"), 2)
            self.assertNotIn("continue-on-error:", job)
        self.assertNotIn("gh release create", producer)
        self.assertNotIn("environment:", jobs["stable-version"])
        self.assertNotIn("gh release create", jobs["stable-version"])

    def test_production_dockerfile_carries_notices_and_all_executables(self):
        dockerfile = (ROOT / "Dockerfile").read_text()
        self.assertEqual(len(re.findall(r"(?m)^FROM .*@sha256:[0-9a-f]{64}", dockerfile)), 2)
        self.assertIn("/opt/licenses /licenses", dockerfile)
        builder, runtime = dockerfile.split("\nFROM gcr.io/distroless/static:nonroot@sha256:", 1)
        self.assertEqual(builder.count("apk add"), 1)
        self.assertIn("RUN apk add --no-cache 'busybox>=1.38.0-r13' 'busybox-binsh>=1.38.0-r13' 'ssl_client>=1.38.0-r13'\n", builder)
        self.assertNotRegex(runtime, r"(?m)^RUN ")
        build = (ROOT / "scripts/build-server-artifact.sh").read_text()
        self.assertIn("-trimpath -buildvcs=false", build)
        self.assertIn("GOAMD64=v1 GOARM64=v8.0", build)
        if component(ROOT) == "iam":
            self.assertIn("./cmd/authorization-migrate", build)
            self.assertIn("opt/server/authorization-migrate", (ROOT / "scripts/check-server-artifact.sh").read_text())

    def test_installer_actual_version_expression_is_strict(self):
        import subprocess
        installer = (ROOT / "scripts/install-oras.sh").read_text()
        patterns = re.findall(r"grep -E '([^']+)'", installer)
        self.assertEqual(len(patterns), 1)
        for version, accepted in (("1.3.4", True), ("1x3x4", False), ("1.3.5", False),
                                  ("1.3.4+Homebrew", False), ("11.3.4", False)):
            result = subprocess.run(["grep", "-E", patterns[0]], input="Version:\t" + version + "\n",
                                    capture_output=True, text=True, timeout=5)
            self.assertEqual(result.returncode == 0, accepted, version)

    def test_neutral_checkout_directory_preserves_component_contracts(self):
        with tempfile.TemporaryDirectory() as temporary:
            checkout = Path(temporary) / "source"
            checkout.mkdir()
            (checkout / "go.mod").write_bytes((ROOT / "go.mod").read_bytes())
            self.assertEqual(component(checkout), component(ROOT))
            (checkout / "go.mod").write_text("module example.org/unknown\\n")
            with self.assertRaises(ValueError):
                component(checkout)


if __name__ == "__main__":
    unittest.main()
