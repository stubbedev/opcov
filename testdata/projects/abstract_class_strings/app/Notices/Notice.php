<?php

namespace App\Notices;

interface Notice
{
    public function mailClass(): string;
}
