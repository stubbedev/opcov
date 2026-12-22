<?php
function opcov_doctor_probe(bool $taken): string
{
    if ($taken) {
        return 'taken';
    }
    return 'not taken';
}
