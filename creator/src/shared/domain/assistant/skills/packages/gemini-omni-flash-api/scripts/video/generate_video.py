#!/usr/bin/env python3
"""
Generates, extends, and edits videos using the Gemini Omni 1.1 Flash model via the google-genai Interactions API.
Can automatically upload local media references using the Files API.
Supports first frame and first+last frame transitions, video extensions (up to 40s),
video references (<VIDEO_REF_0>, etc.), image references, and parallel batch execution.
Uses the official google-genai SDK.
"""

import argparse
from concurrent.futures import ThreadPoolExecutor, as_completed
import json
import os
import sys
from video_inputs import DEFAULT_MODEL, argparse_duration_type, argparse_resolution_type, get_api_key, sanitize_error, slugify
from video_generation import generate_video

if hasattr(sys.stdout, "reconfigure"):
    sys.stdout.reconfigure(line_buffering=True)

def run_job(job):
    """Runs a single generation job inside a thread pool, catching exceptions."""
    prompt = job.get("prompt")
    if not prompt:
        print("Warning: Skipping job with empty prompt.", file=sys.stderr)
        return {"job": job, "status": "SKIPPED", "error": "Empty prompt"}

    first_frame = job.get("first_frame")
    last_frame = job.get("last_frame")
    if last_frame and not first_frame:
        err = "last_frame must be used with first_frame (the model requires a starting frame when specifying a final frame)."
        print(f"[Parallel] Failed: '{prompt}' - Error: {err}", file=sys.stderr)
        return {"job": job, "status": "FAILED", "error": err}

    aspect_ratio = job.get("aspect_ratio", "16:9")
    duration = job.get("duration")
    resolution = job.get("resolution")
    image_path = job.get("image") or job.get("image_reference") or job.get("ref_image")
    video_path = job.get("video")
    extend_video = job.get("extend") or job.get("extend_video")
    video_reference = job.get("video_reference") or job.get("ref_video") or job.get("video_ref")
    task = job.get("task")
    output_path = job.get("output")
    model = job.get("model", DEFAULT_MODEL)
    strip_audio = job.get("strip_audio", False)
    previous_interaction_id = job.get("previous_interaction_id")
    timeout = job.get("timeout", 600)

    if not output_path:
        output_path = f"media/output_{slugify(prompt)}.mp4"

    print(f"[Parallel] Dispatching: '{prompt}' (Output: {output_path})")
    
    try:
        generate_video(
            prompt=prompt,
            model=model,
            aspect_ratio=aspect_ratio,
            duration=duration,
            resolution=resolution,
            first_frame=first_frame,
            last_frame=last_frame,
            image_path=image_path,
            video_path=video_path,
            extend_video=extend_video,
            video_reference=video_reference,
            task=task,
            output_path=output_path,
            strip_audio=strip_audio,
            previous_interaction_id=previous_interaction_id,
            timeout=timeout
        )
        return {"job": job, "status": "SUCCESS", "output_path": output_path}
    except Exception as e:
        cleaned_err = sanitize_error(e)
        print(f"[Parallel] Failed: '{prompt}' - Error: {cleaned_err}", file=sys.stderr)
        return {"job": job, "status": "FAILED", "error": cleaned_err}

class SanitizedArgumentParser(argparse.ArgumentParser):
    """Custom ArgumentParser that ensures any error output is sanitized to prevent secret leaks."""
    def error(self, message):
        sanitized_msg = sanitize_error(message)
        self.print_usage(sys.stderr)
        self.exit(2, f"{self.prog}: error: {sanitized_msg}\n")

def main():
    parser = SanitizedArgumentParser(description="Generate, extend, and edit videos using Gemini Omni 1.1 Flash model via google-genai SDK (supports parallel batch execution).")
    parser.add_argument("prompt", nargs="?", help="Text prompt / instruction for a single video generation")
    parser.add_argument("--first-frame", "-f", help="Local image path or File API URI for starting frame (<FIRST_FRAME>)")
    parser.add_argument("--last-frame", "-l", help="Local image path or File API URI for final transition frame (<LAST_FRAME>). Must be used with --first-frame.")
    parser.add_argument("--image", "--image-reference", "--ref-image", "-i", action="append", dest="image", help="Optional local image path or File API URI for referencing / image-to-video (can be specified multiple times)")
    parser.add_argument("--video", "-v", action="append", help="Optional local video path or File API URI for editing / source video (can be specified multiple times)")
    parser.add_argument("--extend", "-e", help="Optional local video path or File API URI to extend (by up to 10s per turn, up to 40s total)")
    parser.add_argument("--video-reference", "--ref-video", "-vr", action="append", dest="video_reference", help="Optional local video path or File API URI for reference video(s) (<VIDEO_REF_0>, <VIDEO_REF_1>, ...). Ideal duration is ~3s (up to 3 recommended). Can be specified multiple times.")
    parser.add_argument("--task", choices=["text_to_video", "image_to_video", "reference_to_video", "edit", "extend"], default=None, help="Explicit video task mode. Note: omitting task allows combining extensions with reference images and videos.")
    parser.add_argument("--aspect-ratio", default="16:9", choices=["16:9", "9:16"], help="Aspect ratio (default: 16:9, omitted automatically if explicit task='extend' is set)")
    parser.add_argument("--duration", type=argparse_duration_type, default=None, help="Video duration as an integer between 3 and 10 seconds (e.g., 5, 10). Default: None (API/Model decides, typically 10s or matches source)")
    parser.add_argument("--resolution", "-res", type=argparse_resolution_type, default=None, help="Video output resolution: 360p, 720p, 1080p, or 4k (default: 720p). Note: 4k requests take longer to generate.")
    parser.add_argument("--model", default=DEFAULT_MODEL, help=f"Gemini Omni Flash video model ID (default: {DEFAULT_MODEL})")
    parser.add_argument("--output", "-o", help="Local output file path for single generation (default: media/output.mp4)")
    parser.add_argument("--strip-audio", "-a", action="store_true", help="Completely strip/disable audio stream from the input video(s) before uploading so Gemini Omni Flash can regenerate new audio from scratch")
    parser.add_argument("--previous-interaction-id", help="Optional Interaction ID of a previous generation for turn-by-turn editing or extending")
    parser.add_argument("--timeout", type=int, default=600, help="Per-request HTTP timeout in seconds (default: 600). Recommend 900+ for multi-turn 4K extensions up to 40s.")
    
    # Parallel batch configuration options
    parser.add_argument("--batch", help="Path to a JSON file containing an array of generation jobs")
    parser.add_argument("--prompts-file", help="Path to a text file containing one prompt per line to run in parallel")
    parser.add_argument("--concurrency", type=int, default=3, help="Maximum number of concurrent executions (default: 3)")

    args = parser.parse_args()

    if args.last_frame and not args.first_frame:
        parser.error("--last-frame must be used with --first-frame (the model requires a starting frame when specifying a final frame).")

    if not get_api_key():
        print("Error: GEMINI_API_KEY environment variable is not set.", file=sys.stderr)
        sys.exit(1)

    # 1. Handle Batch JSON execution
    if args.batch:
        if not os.path.exists(args.batch):
            print(f"Error: Batch JSON file '{args.batch}' not found.", file=sys.stderr)
            sys.exit(1)
        try:
            with open(args.batch, "r", encoding="utf-8") as f:
                jobs = json.load(f)
            if not isinstance(jobs, list):
                print("Error: Batch JSON file must contain a list/array of job objects.", file=sys.stderr)
                sys.exit(1)
        except Exception as e:
            print(f"Error parsing Batch JSON: {sanitize_error(e)}", file=sys.stderr)
            sys.exit(1)

        print(f"Loaded {len(jobs)} jobs from batch JSON. Running with concurrency={args.concurrency}...")

    # 2. Handle Prompts File execution
    elif args.prompts_file:
        if not os.path.exists(args.prompts_file):
            print(f"Error: Prompts file '{args.prompts_file}' not found.", file=sys.stderr)
            sys.exit(1)
        
        jobs = []
        with open(args.prompts_file, "r", encoding="utf-8") as f:
            for line in f:
                line = line.strip()
                if line and not line.startswith("#"):
                    jobs.append({
                        "prompt": line,
                        "aspect_ratio": args.aspect_ratio,
                        "duration": args.duration,
                        "resolution": args.resolution,
                        "first_frame": args.first_frame,
                        "last_frame": args.last_frame,
                        "image": args.image,
                        "video": args.video,
                        "extend": args.extend,
                        "video_reference": args.video_reference,
                        "task": args.task,
                        "model": args.model,
                        "strip_audio": args.strip_audio,
                        "previous_interaction_id": args.previous_interaction_id,
                        "timeout": args.timeout
                    })
        print(f"Loaded {len(jobs)} prompts from text file. Running with concurrency={args.concurrency}...")

    # 3. Handle standard single prompt execution
    else:
        if not args.prompt:
            parser.print_help()
            sys.exit(1)
            
        output_path = args.output if args.output else "media/output.mp4"
        try:
            generate_video(
                prompt=args.prompt,
                model=args.model,
                aspect_ratio=args.aspect_ratio,
                duration=args.duration,
                resolution=args.resolution,
                first_frame=args.first_frame,
                last_frame=args.last_frame,
                image_path=args.image,
                video_path=args.video,
                extend_video=args.extend,
                video_reference=args.video_reference,
                task=args.task,
                output_path=output_path,
                strip_audio=args.strip_audio,
                previous_interaction_id=args.previous_interaction_id,
                timeout=args.timeout
            )
            sys.exit(0)
        except Exception as e:
            print(f"Error: Generation failed: {sanitize_error(e)}", file=sys.stderr)
            sys.exit(1)

    # Parallel Execution Loop
    if not jobs:
        print("Warning: No valid jobs found to execute.")
        sys.exit(0)

    results = []
    with ThreadPoolExecutor(max_workers=args.concurrency) as executor:
        futures = {executor.submit(run_job, job): job for job in jobs}
        for future in as_completed(futures):
            results.append(future.result())

    # Print Batch Results Summary
    print("\n" + "="*50)
    print("BATCH PARALLEL EXECUTION SUMMARY")
    print("="*50)
    success_count = sum(1 for r in results if r["status"] == "SUCCESS")
    failed_count = sum(1 for r in results if r["status"] == "FAILED")
    skipped_count = sum(1 for r in results if r["status"] == "SKIPPED")
    
    print(f"Total: {len(results)} | Success: {success_count} | Failed: {failed_count} | Skipped: {skipped_count}\n")
    for r in results:
        status_str = r["status"]
        prompt = r["job"].get("prompt")
        if r["status"] == "SUCCESS":
            print(f"  [{status_str}] '{prompt}' -> {r['output_path']}")
        else:
            print(f"  [{status_str}] '{prompt}' -> Error: {r.get('error')}")
    print("="*50)

    if failed_count > 0:
        sys.exit(1)
    sys.exit(0)

if __name__ == "__main__":
    main()
