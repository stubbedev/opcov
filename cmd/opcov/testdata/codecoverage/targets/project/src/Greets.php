<?php

namespace App;

trait Greets
{
    use Whispers;

    public function greet(): string
    {
        return 'hello ' . $this->whisper();
    }
}
