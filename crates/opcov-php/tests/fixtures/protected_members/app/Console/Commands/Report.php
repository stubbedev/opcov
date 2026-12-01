<?php

namespace App\Console\Commands;

class Report extends BaseCommand
{
    use Formats;

    protected const LIMIT = 10;

    protected $signature = 'app:report';

    protected $description = 'Print the report';

    protected $help = 'Prints every line';

    protected $hidden = false;

    protected $aliases = ['report'];

    protected $isolated = true;

    protected $width = 10;

    public function handle(): int
    {
        return strlen($this->format()) + $this->width;
    }

    protected function format(): string
    {
        return $this->pad('report');
    }
}
