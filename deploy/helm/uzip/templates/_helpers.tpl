{{/* All production images, including the topic job, use the same release manifest. */}}
{{- define "uzip.image" -}}
{{- $global := .root.Values.global -}}
{{- $digest := index $global.imageDigests .name -}}
{{- $image := printf "%s/uzip-%s" (trimSuffix "/" $global.imageRegistry) .name -}}
{{- if $digest -}}
{{- if not (regexMatch "^sha256:[a-f0-9]{64}$" $digest) }}{{ fail (printf "invalid digest for %s" .name) }}{{ end -}}
{{- printf "%s@%s" $image $digest -}}
{{- else -}}
{{- if or $global.requireDigests (not (empty $global.imageDigests)) }}{{ fail (printf "missing digest for %s" .name) }}{{ end -}}
{{- printf "%s:%s" $image (required "global.imageTag is required" $global.imageTag) -}}
{{- end -}}
{{- end -}}

{{- define "uzip.secretName" -}}
{{- default (printf "%s-secrets" .Release.Name) .Values.existingSecret -}}
{{- end -}}

{{- define "uzip.secretEnv" -}}
{{- range $key := .keys }}
- name: {{ $key }}
  valueFrom:
    secretKeyRef:
      name: {{ include "uzip.secretName" $.root }}
      key: {{ $key }}
      {{- if hasPrefix "NOTIFICATION_" $key }}
      optional: true
      {{- end }}
{{- end }}
{{- end -}}

{{- define "uzip.restricted" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
capabilities: { drop: ["ALL"] }
{{- end -}}
