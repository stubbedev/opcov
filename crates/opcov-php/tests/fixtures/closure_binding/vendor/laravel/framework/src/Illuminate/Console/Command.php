<?php

namespace Illuminate\Console;

class Command
{
    protected $signature;

    protected $description = '';

    /**
     * @param  string  $string
     * @return void
     */
    public function info($string)
    {
        $this->line($string);
    }

    /**
     * @param  string  $string
     * @return void
     */
    protected function line($string)
    {
    }
}
