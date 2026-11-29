"""Build and execute the Omni Flash SDK video interaction."""

from google import genai
from google.genai import types, errors
from video_inputs import DEFAULT_MODEL, download_video_file, get_api_key, parse_and_validate_duration, parse_and_validate_resolution, resolve_or_upload_asset, sanitize_error, strip_query_params

def generate_video(
    prompt,
    model=DEFAULT_MODEL,
    aspect_ratio="16:9",
    duration=None,
    resolution=None,
    first_frame=None,
    last_frame=None,
    image_path=None,
    image_reference=None,
    video_path=None,
    extend_video=None,
    video_reference=None,
    task=None,
    output_path="output.mp4",
    strip_audio=False,
    previous_interaction_id=None,
    timeout=600
):
    """Creates an interaction with the video model and downloads the resulting video using the official google-genai SDK."""
    if not get_api_key():
        raise RuntimeError("Error: GEMINI_API_KEY environment variable is not set.")

    # Validation: last_frame requires first_frame
    if last_frame and not first_frame:
        raise ValueError("--last-frame must be used with --first-frame (the model requires a starting frame when specifying a final frame).")

    duration = parse_and_validate_duration(duration)
    input_parts = []

    # Collect reference images (supporting image_path and image_reference aliases)
    ref_images = []
    if image_path:
        if isinstance(image_path, list):
            ref_images.extend(image_path)
        else:
            ref_images.append(image_path)
    if image_reference:
        if isinstance(image_reference, list):
            ref_images.extend(image_reference)
        else:
            ref_images.append(image_reference)

    # Collect reference videos
    ref_videos = []
    if video_reference:
        if isinstance(video_reference, list):
            ref_videos.extend(video_reference)
        else:
            ref_videos.append(video_reference)

    if len(ref_videos) > 3:
        print(f"Note: {len(ref_videos)} reference videos provided. The ideal number of reference videos is up to 3 (though more are supported).")

    # 1. Resolve and add first frame image
    f1_uri = None
    f1_mime = None
    if first_frame:
        f1_uri, f1_mime = resolve_or_upload_asset(first_frame, "image/png")
        input_parts.append({
            "type": "image",
            "uri": f1_uri,
            "mime_type": f1_mime
        })

    # 2. Resolve and add last frame image (must follow first frame)
    if last_frame:
        if last_frame == first_frame and f1_uri:
            # Re-use already uploaded asset for looping video
            input_parts.append({
                "type": "image",
                "uri": f1_uri,
                "mime_type": f1_mime
            })
        else:
            f2_uri, f2_mime = resolve_or_upload_asset(last_frame, "image/png")
            input_parts.append({
                "type": "image",
                "uri": f2_uri,
                "mime_type": f2_mime
            })

    # 3. Resolve and add general reference image inputs (<IMAGE_REF_0>, ...)
    for img in ref_images:
        img_uri, img_mime = resolve_or_upload_asset(img, "image/png")
        input_parts.append({
            "type": "image",
            "uri": img_uri,
            "mime_type": img_mime
        })

    # 4. Resolve and add source video for extension or editing
    if extend_video:
        ext_uri, ext_mime = resolve_or_upload_asset(extend_video, "video/mp4", strip_audio=strip_audio)
        input_parts.append({
            "type": "video",
            "uri": ext_uri,
            "mime_type": ext_mime
        })

    if video_path:
        if isinstance(video_path, list):
            for path in video_path:
                vid_uri, vid_mime = resolve_or_upload_asset(path, "video/mp4", strip_audio=strip_audio)
                input_parts.append({
                    "type": "video",
                    "uri": vid_uri,
                    "mime_type": vid_mime
                })
        else:
            vid_uri, vid_mime = resolve_or_upload_asset(video_path, "video/mp4", strip_audio=strip_audio)
            input_parts.append({
                "type": "video",
                "uri": vid_uri,
                "mime_type": vid_mime
            })

    # 5. Resolve and add reference videos (<VIDEO_REF_0>, <VIDEO_REF_1>, ...)
    for ref_vid in ref_videos:
        rv_uri, rv_mime = resolve_or_upload_asset(ref_vid, "video/mp4", strip_audio=strip_audio)
        input_parts.append({
            "type": "video",
            "uri": rv_uri,
            "mime_type": rv_mime
        })

    # 6. Format and add text prompt with appropriate role tags if not explicitly declared
    prompt_text = prompt

    if "[# Sources" not in prompt and "[# References" not in prompt:
        if extend_video:
            sources_part = "[# Sources <VIDEO_0>@Video1]"
            ref_parts = []
            img_start_num = (2 if last_frame and last_frame != first_frame else 1) if first_frame else 0
            for idx, _ in enumerate(ref_images):
                ref_parts.append(f"<IMAGE_REF_{idx}>@Image{img_start_num + idx + 1}")
            vid_start_num = 1
            if video_path:
                if isinstance(video_path, list):
                    vid_start_num += len(video_path)
                else:
                    vid_start_num += 1
            for idx, _ in enumerate(ref_videos):
                ref_parts.append(f"<VIDEO_REF_{idx}>@Video{vid_start_num + idx + 1}")

            if ref_parts:
                prompt_text = f"{sources_part} [# References {' '.join(ref_parts)}] {prompt_text}"
            else:
                prompt_text = f"{sources_part} {prompt_text}"
        elif first_frame and last_frame:
            if "<FIRST_FRAME>" not in prompt and "<LAST_FRAME>" not in prompt:
                prompt_text = f"<FIRST_FRAME> <LAST_FRAME> {prompt_text}"
        elif first_frame:
            if "<FIRST_FRAME>" not in prompt:
                prompt_text = f"<FIRST_FRAME> {prompt_text}"

    input_parts.append({
        "type": "text",
        "text": prompt_text
    })

    # Construct response_format video configuration
    video_config = {
        "type": "video",
        "delivery": "uri"
    }

    # Only omit aspect_ratio if task is explicitly 'extend'
    if task != "extend":
        video_config["aspect_ratio"] = aspect_ratio

    if duration:
        video_config["duration"] = duration

    if resolution:
        video_config["resolution"] = parse_and_validate_resolution(resolution)

    # Construct generation_config if task is explicitly specified and no previous_interaction_id is used
    generation_config = None
    if task and not previous_interaction_id:
        generation_config = {
            "video_config": {
                "task": task
            }
        }

    res_display = video_config.get("resolution", "default (720p)")
    print(f"\nSending generation request using official google-genai SDK and model '{model}'...")
    print(f"Prompt: '{prompt_text}' | Aspect Ratio: {video_config.get('aspect_ratio', 'inherited')} | Resolution: {res_display} | Duration: {duration or 'default'}")
    if res_display == "4k":
        print("Note: 4K video generation selected. Processing high-resolution video may take longer to complete.")
    if task:
        print(f"Task Mode: {task}")

    # Initialize the client with explicit per-request timeout bounds in milliseconds
    timeout_s = int(timeout) if timeout else 600
    if timeout_s <= 0:
        raise ValueError(f"Timeout must be greater than 0 (got {timeout}).")
    client = genai.Client(http_options=types.HttpOptions(timeout=timeout_s * 1000))
    create_kwargs = {
        "model": model,
        "input": input_parts,
        "response_format": video_config,
    }
    if generation_config:
        create_kwargs["generation_config"] = generation_config
    if previous_interaction_id:
        create_kwargs["previous_interaction_id"] = previous_interaction_id

    try:
        interaction = client.interactions.create(**create_kwargs)
    except errors.APIError as e:
        raise RuntimeError(f"API Error generating video via SDK: {sanitize_error(e)}")
    except Exception as e:
        raise RuntimeError(f"Error generating video via SDK: {sanitize_error(e)}")

    print(f"Generation complete for '{prompt}'! Processing response...")

    interaction_id = interaction.id
    if interaction_id:
        print(f"Interaction ID: {interaction_id}")

    output_video = interaction.output_video
    if not output_video or not output_video.uri:
        err_msg = f"No video content found in response for '{prompt}'."
        if video_path or extend_video or ref_videos:
            err_msg += (
                "\nWARNING: IMPORTANT REGIONAL RESTRICTION: Uploading videos to use for video edits, extensions, or references is "
                "not available in the EEA, Switzerland, United Kingdom, and some US states."
            )
        raise RuntimeError(err_msg)

    video_uri = output_video.uri
    print(f"Generated video URI for '{prompt}': {strip_query_params(video_uri)}")

    # Download the final video using the official google-genai SDK
    download_video_file(output_video or video_uri, output_path, client=client)
