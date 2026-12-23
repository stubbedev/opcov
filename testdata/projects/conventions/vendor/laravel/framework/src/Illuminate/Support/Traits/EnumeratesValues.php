<?php

namespace Illuminate\Support\Traits;

trait EnumeratesValues
{
    public function toArray()
    {
        return [];
    }

    public function jsonSerialize(): array
    {
        return [];
    }

    public function toJson($options = 0)
    {
        return json_encode($this->jsonSerialize(), $options);
    }

    public function toPrettyJson(int $options = 0)
    {
        return $this->toJson(JSON_PRETTY_PRINT | $options);
    }

    public function __toString()
    {
        return $this->toJson();
    }
}
