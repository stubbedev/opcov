<?php

namespace App;

class Refills
{
    public function overridable(CleanType $kind): string
    {
        $this->assign($kind);

        return $kind?->value;
    }

    public function assign(CleanType &$out): void
    {
        $out = CleanType::ADMIN;
    }
}

final class Emptied extends Refills
{
    public function assign(CleanType &$out): void
    {
        $out = null;
    }
}
