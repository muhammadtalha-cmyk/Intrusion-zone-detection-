# Third-party provenance

Motiongate V1 source patterns and model were adapted at the user's request from:
https://github.com/muhammadtalha-cmyk/motion-detect-pipe-line-version-1
Commit: f35fc1d7cb98c5eea0fd88a5994b3f0692074de9

The inspected V1 tree had no top-level license file. This package does not assign a new license to that upstream source or model. See detector/MODEL.md for model checksum and provenance.

Go dependencies are pinned by go.mod/go.sum and copied into vendor/ with their upstream license files and notices. vendor/modules.txt records versions. Python packages are installed separately according to detector/requirements.txt and retain their own licenses. ffmpeg is an external prerequisite and is not bundled.
