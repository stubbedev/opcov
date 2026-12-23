<?php

namespace App\Reports;

class Printer
{
    protected $report;

    public function __construct()
    {
        $this->report = new Report();
    }

    public function print(): string
    {
        return $this->report->render();
    }
}
