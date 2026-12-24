# Budget rules

Pass a partial JSON object via `--budget file.json`. Defaults are shown below.

```json
{
  "max_cls_delta": 0.03,
  "max_loaf_ms": 80,
  "max_changed_pct": 4,
  "max_extra_flickers": 0
}
```

- The CLS and flash limits compare candidate minus baseline.
- The long frame limit applies to the candidate's longest reported Long Animation Frame. Chrome only reports frames above 50 ms.
- The visual limit applies to a continuous interval of 100 ms or to the final sample. A shorter flash can trip the flicker limit.
- Visual evidence that overlaps a layout shift or flash can appear under that finding.

Keep the environment, viewport and input data stable. Check the original budgets into source control.
