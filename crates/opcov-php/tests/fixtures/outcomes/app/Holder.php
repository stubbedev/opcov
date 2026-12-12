<?php

namespace App;

final class Holder
{
    private CleanType $late;

    private CleanType $preset = CleanType::ADMIN;

    public function __construct(private CleanType $promoted)
    {
    }

    public function late(): CleanType
    {
        return $this->late ?? CleanType::NORMAL;
    }

    public function preset(): CleanType
    {
        return $this->preset ?? CleanType::NORMAL;
    }

    public function promoted(): CleanType
    {
        return $this->promoted ?? CleanType::NORMAL;
    }
}
