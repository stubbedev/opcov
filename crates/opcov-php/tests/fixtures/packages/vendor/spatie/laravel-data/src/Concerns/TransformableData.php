<?php

namespace Spatie\LaravelData\Concerns;

trait TransformableData
{
    public function transform(mixed $transformationContext = null): array
    {
        return [];
    }

    public function all(): array
    {
        return $this->transform();
    }

    public function toArray(): array
    {
        return $this->transform();
    }

    public function toJson($options = 0): string
    {
        return json_encode($this->transform(), $options);
    }

    public function jsonSerialize(): array
    {
        return $this->transform();
    }
}
