# upscale

Shows a 4x copy of an image in monbooru's viewer (needs monworker).

Click **4x** in the viewer, or **Upscale** on the image's page to make the copy in advance. It takes from a few seconds to a few minutes without a GPU. The original file is never changed.

The Registry tab also installs its model on your worker. To do it by hand:

1. Create a `realesrgan-x4` folder in the worker's models folder.
2. Download [`model.onnx`](https://huggingface.co/skillsafe-ai/realesrgan-x4plus-anime-6b/resolve/c001be50fae1c7a2bae8b2b4dec5e6fcbdbcca96/model.onnx) (18 MB) into it.
3. Next to it, create a `model.json` with:

```json
{
  "version": 1,
  "kind": "upscaler",
  "scale": 4
}
```

[How to install it or make your own from it](https://github.com/monbooru/registry/tree/main/examples#plugins). Licensed under the [AGPL-3.0](LICENSE).
