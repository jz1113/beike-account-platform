"""Media input preparation, validation and download for the Omni Flash SDK example."""

import argparse
import os
import re
import subprocess
import sys
import urllib.parse
import uuid
from google import genai
from google.genai import types, errors

sys.path.append(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from upload_file import upload_file, wait_for_active

DEFAULT_MODEL = "gemini-omni-1.1-flash"

def get_api_key():
    """Retrieves API key strictly from GEMINI_API_KEY environment variable."""
    return os.environ.get("GEMINI_API_KEY")

def strip_query_params(url):
    """Strips query parameters from URL for clean logging and security."""
    if not url:
        return ""
    parsed = urllib.parse.urlparse(url)
    return urllib.parse.urlunparse(parsed._replace(query=""))

def sanitize_error(err):
    """Sanitizes error messages by redacting API keys, tokens, query parameters, internal provider URLs, and raw response bodies."""
    if not err:
        return ""

    # If it is an SDK APIError, prefer clean code + status + message over raw dictionary dump
    if isinstance(err, errors.APIError):
        parts = []
        if getattr(err, "code", None):
            parts.append(str(err.code))
        if getattr(err, "status", None):
            parts.append(f"({err.status})")
        if getattr(err, "message", None):
            parts.append(f": {err.message}")
        elif getattr(err, "details", None):
            parts.append(f": {err.details}")
        err_str = " ".join(parts) if parts else str(err)
    else:
        err_str = str(err)

    # 1. Directly redact the active API key value if present
    key = get_api_key()
    if key and len(key) >= 8:
        err_str = err_str.replace(key, "[REDACTED_KEY]")

    # 2. Redact known Google API key & OAuth token patterns:
    # Classic Google API key: AIza... (30-45 chars)
    err_str = re.sub(r'AIza[0-9A-Za-z_\-]{30,}', '[REDACTED_KEY]', err_str)
    # Newer Google Cloud / Gemini API key: AQ....
    err_str = re.sub(r'AQ\.[0-9A-Za-z_\-]{20,}', '[REDACTED_KEY]', err_str)
    # Google OAuth access token: ya29....
    err_str = re.sub(r'ya29\.[0-9A-Za-z_\-]+', '[REDACTED_TOKEN]', err_str)
    # Bearer tokens
    err_str = re.sub(r'Bearer\s+[A-Za-z0-9_\-\.]+', 'Bearer [REDACTED_TOKEN]', err_str, flags=re.IGNORECASE)

    # 3. Strip sensitive query parameters from any URLs (key, token, secret, signature)
    err_str = re.sub(r'([?&](?:key|api_key|apiKey|access_token|auth|signature)=)[^&\s"\'<>()]+', r'\1[REDACTED]', err_str)

    # 4. Strip internal Google / provider infrastructure URLs & hosts
    err_str = re.sub(r'https?://[a-zA-Z0-9.\-_]*\.corp\.goog[^\s"\'<>)]*', '[INTERNAL_HOST]', err_str)
    err_str = re.sub(r'https?://[a-zA-Z0-9.\-_]*\.sandbox\.googleapis\.com[^\s"\'<>)]*', '[SANDBOX_ENDPOINT]', err_str)
    err_str = re.sub(r'https?://(?:generativelanguage|aiplatform)\.googleapis\.com/v[0-9a-z_]+/', '[API_ENDPOINT]/', err_str)

    # 5. Redact raw response bodies (once a body= marker is found, redact the remainder)
    err_str = re.sub(r'\bbody\s*=.*\Z', 'body=[REDACTED_BODY]', err_str, flags=re.IGNORECASE | re.DOTALL)

    # 6. Strip HTML error pages / raw HTML response bodies
    if "<html" in err_str.lower() or "<!doctype" in err_str.lower() or "<body" in err_str.lower():
        title_match = re.search(r'<title>(.*?)</title>', err_str, re.IGNORECASE)
        if title_match:
            err_str = f"HTTP Error Response: {title_match.group(1).strip()}"
        else:
            err_str = re.sub(r'<[^>]+>', ' ', err_str)

    # 7. Collapse excessive whitespace and cap oversized error dumps
    err_str = re.sub(r'\s+', ' ', err_str).strip()
    if len(err_str) > 500:
        err_str = err_str[:497] + "..."

    return err_str

def is_file_uri(uri):
    """Returns True if the string is a standard Gemini File URI."""
    if not uri:
        return False
    return "files/" in uri and ("generativelanguage.googleapis.com" in uri or uri.startswith("files/"))

def normalize_file_uri(uri):
    """Normalizes any File API URI/reference to the standard format with query parameters stripped."""
    if not uri:
        return None
    match = re.search(r'files/([a-zA-Z0-9]+)', uri)
    if match:
        file_id = match.group(1)
        return f"https://generativelanguage.googleapis.com/files/{file_id}"
    return strip_query_params(uri)

def slugify(text):
    """Converts a text prompt into a safe, descriptive filename slug."""
    text = text.lower()
    text = re.sub(r'[^a-z0-9]+', '_', text)
    return text.strip('_')[:50]

def parse_and_validate_duration(value):
    """Parses and formats a duration integer between 3 and 10 with optional 's' suffix."""
    if value is None:
        return None
    if isinstance(value, (int, float)):
        val = float(value)
    else:
        clean_value = str(value).strip().lower()
        if clean_value in ('none', ''):
            return None
        if clean_value.endswith('s'):
            clean_value = clean_value[:-1]
        try:
            val = float(clean_value)
        except ValueError:
            raise ValueError(f"Invalid duration value: '{value}'. Must be an integer (e.g., 5, 10).")

    if not val.is_integer():
        raise ValueError(f"Duration must be an integer, not a float (e.g., got {value}).")

    val_int = int(val)
    if val_int < 3 or val_int > 10:
        raise ValueError(f"Duration must be between 3 (inclusive) and 10 (inclusive) seconds. Got {val_int}.")

    return f"{val_int}s"

def argparse_duration_type(value):
    """argparse type converter for validating duration."""
    if value is None or str(value).strip().lower() in ('none', ''):
        return None
    try:
        return parse_and_validate_duration(value)
    except ValueError as e:
        raise argparse.ArgumentTypeError(str(e))

def parse_and_validate_resolution(value):
    """Validates and normalizes video output resolution to '360p', '720p', '1080p', or '4k'."""
    if value is None:
        return None
    val = str(value).strip().lower()
    if val in ('none', ''):
        return None
    valid_resolutions = {"360p", "720p", "1080p", "4k"}
    if val in valid_resolutions:
        return val
    raise ValueError(
        f"Invalid resolution '{value}'. Supported resolutions for Gemini Omni Flash are: 360p, 720p, 1080p, 4k."
    )

def argparse_resolution_type(value):
    """argparse type converter for validating video resolution."""
    if value is None or str(value).strip().lower() in ('none', ''):
        return None
    try:
        return parse_and_validate_resolution(value)
    except ValueError as e:
        raise argparse.ArgumentTypeError(str(e))

def resolve_or_upload_asset(asset_path, mime_type, strip_audio=False):
    """
    If asset_path is a File API URI, returns it directly (normalized).
    If it is a local file path, uploads it and returns its File API URI (normalized).
    """
    if not asset_path:
        return None, None

    if not get_api_key():
        raise RuntimeError("Error: GEMINI_API_KEY environment variable is not set.")

    if is_file_uri(asset_path):
        if strip_audio:
            raise ValueError(
                "Error: --strip-audio cannot be applied to an existing remote File API URI. "
                "Please provide a local video file so audio can be stripped before upload."
            )
        normalized = normalize_file_uri(asset_path)
        print(f"Using existing File URI: {strip_query_params(normalized)}")
        return normalized, mime_type

    if os.path.exists(asset_path):
        upload_path = asset_path
        temp_stripped_path = None

        try:
            if strip_audio:
                print(f"Detected local asset path '{asset_path}'. Stripping audio before upload...")

                # Check if ffmpeg is available
                try:
                    subprocess.run(["ffmpeg", "-version"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=True)
                except (subprocess.SubprocessError, FileNotFoundError):
                    raise RuntimeError(
                        "Error: ffmpeg is not installed or not found in system PATH. "
                        "ffmpeg is required to strip audio from local videos when --strip-audio is specified."
                    )

                os.makedirs("media", exist_ok=True)
                base_name = os.path.basename(asset_path)
                name, ext = os.path.splitext(base_name)
                temp_stripped_path = os.path.join("media", f"temp_stripped_{name}_{uuid.uuid4().hex}{ext}")

                # Fast stream-copy audio stripping
                cmd = ["ffmpeg", "-y", "-i", asset_path, "-c:v", "copy", "-an", temp_stripped_path]
                proc = subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
                if proc.returncode != 0:
                    err_msg = sanitize_error(proc.stderr.strip()) if proc.stderr else "Unknown ffmpeg error"
                    raise RuntimeError(f"ffmpeg failed to strip audio from '{asset_path}': {err_msg}")

                print(f"Successfully stripped audio. Temporary video file created at: {temp_stripped_path}")
                upload_path = temp_stripped_path

            print(f"Uploading asset '{upload_path}'...")
            file_meta = upload_file(upload_path)
            file_name = file_meta.get("name")
            # Wait for file to become active
            file_meta = wait_for_active(file_name)
            normalized = normalize_file_uri(file_meta.get("uri"))

            # Handle both mimeType and mime_type key formats returned from upload_file
            returned_mime = file_meta.get("mimeType") or file_meta.get("mime_type")
            return normalized, returned_mime
        finally:
            # Clean up temporary stripped file if we created one, guaranteed in finally block
            if temp_stripped_path and os.path.exists(temp_stripped_path):
                try:
                    os.remove(temp_stripped_path)
                    print(f"Cleaned up temporary video file: {temp_stripped_path}")
                except Exception as e:
                    print(f"Warning: Failed to remove temporary file {temp_stripped_path}: {sanitize_error(e)}", file=sys.stderr)
    else:
        raise FileNotFoundError(f"Asset path '{asset_path}' is neither a valid File API URI nor a local file path.")

def download_video_file(file_or_uri, output_path, client=None):
    """Downloads generated video file using the official google-genai SDK files.download method."""
    if not file_or_uri:
        raise ValueError("Download error: file reference or URI is required.")

    if not get_api_key():
        raise RuntimeError("Error: GEMINI_API_KEY environment variable is not set.")

    if client is None:
        client = genai.Client()

    display_uri = getattr(file_or_uri, "uri", str(file_or_uri))
    print(f"Downloading video from {strip_query_params(display_uri)} to {output_path} via SDK...")
    try:
        download_target = getattr(file_or_uri, "uri", file_or_uri)
        video_bytes = client.files.download(file=download_target)
        parent_dir = os.path.dirname(output_path)
        if parent_dir:
            os.makedirs(parent_dir, exist_ok=True)

        with open(output_path, "wb") as f:
            f.write(video_bytes)
        print(f"Video successfully saved to: {output_path}")
    except Exception as e:
        raise RuntimeError(f"Error downloading video file via SDK: {sanitize_error(e)}")
