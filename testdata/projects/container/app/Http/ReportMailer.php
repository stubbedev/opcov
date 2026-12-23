<?php

namespace App\Http;

class ReportMailer
{
    public function __construct(array $reports)
    {
        foreach ($reports as $report) {
            $report->render();
        }
    }
}
